// SPDX-License-Identifier: GPL-2.0
//go:build ignore

/*
 * SCX_MUS — Mostly Unfair Scheduler
 *
 * A weighted virtual-time sched_ext scheduler for Linux 6.12 mainline.
 * Uses vmlinux.h (kernel BTF) directly — no dependency on the external
 * sched-ext/scx userspace repo.
 *
 * Priority model:
 *   - Tasks in cgroups listed in high_prio_cgroups accumulate vruntime 4x
 *     slower, effectively receiving 4x more CPU time under contention.
 *   - All other tasks run at normal weight (equivalent to CFS nice 0).
 *
 * Architecture:
 *   - Single global DSQ ordered by vruntime (virtual runtime).
 *   - All CPUs pull from the same queue — simple but effective for
 *     small-to-medium core counts typical of EKS nodes.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

/*
 * ─── SCX constants and helpers ───────────────────────────────────────────────
 * These are defined in the kernel's include/linux/sched/ext.h but not exposed
 * via vmlinux.h BTF. We replicate the stable ABI values here.
 */

/* Built-in DSQ IDs used by the kernel */
#define SCX_DSQ_LOCAL		0x8000000000000000ULL
#define SCX_DSQ_GLOBAL		0x8000000000000001ULL
#define SCX_DSQ_LOCAL_ON	0x8000000000000002ULL
#define SCX_DSQ_INVALID		0x8000000000000003ULL

/* Enqueue flags */
#define SCX_ENQ_WAKEUP		(1LLU << 0)
#define SCX_ENQ_HEAD		(1LLU << 4)
#define SCX_ENQ_PREEMPT		(1LLU << 29)
#define SCX_ENQ_REENQ		(1LLU << 40)
#define SCX_ENQ_LAST		(1LLU << 41)

/* Kick flags */
#define SCX_KICK_IDLE		(1LLU << 0)
#define SCX_KICK_PREEMPT	(1LLU << 1)
#define SCX_KICK_WAIT		(1LLU << 2)

/* Slice default (used if we don't set one) */
#define SCX_SLICE_DFL		20000000ULL  /* 20ms */

/* DSQ insert flags */
#define SCX_DSQ_INSERT_HEAD	(1LLU << 0)

/*
 * ─── Scheduler parameters ────────────────────────────────────────────────────
 */

/* Custom DSQ ID for our global queue (must not collide with built-in IDs) */
#define SHARED_DSQ_ID		1025

/* Weight constants for vruntime calculation */
#define NORMAL_PRIORITY		1024
#define HIGH_PRIORITY		4096

/* Default time slice: 10ms */
const volatile u64 slice_ns = 10000000ULL;

/*
 * ─── BPF maps ────────────────────────────────────────────────────────────────
 */

char _license[] SEC("license") = "GPL";

/*
 * Per-task context stored in task-local storage.
 * Avoids global locks or hash lookups on the hot path.
 */
struct task_ctx {
	u64 last_run_at;
};

struct {
	__uint(type, BPF_MAP_TYPE_TASK_STORAGE);
	__uint(map_flags, BPF_F_NO_PREALLOC);
	__type(key, int);
	__type(value, struct task_ctx);
} task_ctx_stor SEC(".maps");

/*
 * Registry of cgroup IDs that should receive high-priority scheduling.
 * Populated by the userspace QUACK agent via the pinned map.
 * Key: cgroup inode number (u64), Value: unused (u64)
 */
struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 100);
	__type(key, u64);
	__type(value, u64);
} high_prio_cgroups SEC(".maps");

/*
 * ─── Global state ────────────────────────────────────────────────────────────
 */

/* Monotonically advancing virtual time (global clock for the DSQ) */
static u64 vtime_now;

/*
 * UEI (User Exit Info) — stores exit reason when the scheduler is unloaded.
 * The kernel writes into this on abnormal exit so userspace can read it.
 */
struct user_exit_info {
	int		kind;
	s64		reason;
	char		msg[128];
};

struct {
	__uint(type, BPF_MAP_TYPE_ARRAY);
	__uint(max_entries, 1);
	__type(key, u32);
	__type(value, struct user_exit_info);
} uei_data SEC(".maps");

/*
 * ─── Extern kfunc declarations ───────────────────────────────────────────────
 * These are sched_ext kfuncs provided by the kernel. Declared as externs
 * so the BPF verifier resolves them at load time via BTF.
 */

extern s32 scx_bpf_create_dsq(u64 dsq_id, s32 node) __ksym;
extern void scx_bpf_dsq_insert_vtime(struct task_struct *p, u64 dsq_id,
				      u64 slice, u64 vtime, u64 enq_flags) __ksym;
extern bool scx_bpf_dsq_move_to_local(u64 dsq_id) __ksym;

/*
 * ─── Helper functions ────────────────────────────────────────────────────────
 */

static __always_inline struct task_ctx *lookup_task_ctx(struct task_struct *p)
{
	return bpf_task_storage_get(&task_ctx_stor, p, 0,
				    BPF_LOCAL_STORAGE_GET_F_CREATE);
}

/* time_before: true if @a is before @b in the vtime timeline */
static __always_inline bool time_before(u64 a, u64 b)
{
	return (s64)(a - b) < 0;
}

/*
 * ─── sched_ext ops ───────────────────────────────────────────────────────────
 */

/*
 * select_cpu: Choose which CPU the task should run on.
 * Policy: return prev_cpu (preserve cache locality).
 */
SEC("struct_ops/mus_select_cpu")
s32 BPF_PROG(mus_select_cpu, struct task_struct *p, s32 prev_cpu, u64 wake_flags)
{
	return prev_cpu;
}

/*
 * enqueue: Place the task into our global DSQ ordered by vruntime.
 * The vruntime ordering ensures that tasks which have consumed less
 * virtual time get scheduled first.
 */
SEC("struct_ops/mus_enqueue")
void BPF_PROG(mus_enqueue, struct task_struct *p, u64 enq_flags)
{
	scx_bpf_dsq_insert_vtime(p, SHARED_DSQ_ID, slice_ns,
				 p->scx.dsq_vtime, 0);
}

/*
 * dispatch: Called when a CPU needs work. Pull from our global DSQ.
 */
SEC("struct_ops/mus_dispatch")
void BPF_PROG(mus_dispatch, s32 cpu, struct task_struct *prev)
{
	scx_bpf_dsq_move_to_local(SHARED_DSQ_ID);
}

/*
 * running: Task is starting to execute on a CPU.
 * Record the wall-clock start time and advance the global vtime.
 */
SEC("struct_ops/mus_running")
void BPF_PROG(mus_running, struct task_struct *p)
{
	struct task_ctx *tctx = lookup_task_ctx(p);
	if (!tctx)
		return;

	tctx->last_run_at = bpf_ktime_get_ns();

	if (time_before(vtime_now, p->scx.dsq_vtime))
		vtime_now = p->scx.dsq_vtime;
}

/*
 * stopping: Task is being descheduled.
 * Compute wall-clock execution time and update the task's vruntime
 * using cgroup-based weights.
 *
 * Higher weight → slower vruntime growth → scheduled sooner next time.
 * This is the core of the "mostly unfair" policy.
 */
SEC("struct_ops/mus_stopping")
void BPF_PROG(mus_stopping, struct task_struct *p, bool runnable)
{
	struct task_ctx *tctx = lookup_task_ctx(p);
	if (!tctx)
		return;

	u64 now = bpf_ktime_get_ns();
	u64 delta_exec = now - tctx->last_run_at;

	if ((s64)delta_exec < 0)
		delta_exec = 0;

	/* Determine priority based on cgroup membership */
	u64 cgroup_id = bpf_get_current_cgroup_id();
	u32 task_weight = NORMAL_PRIORITY;

	if (bpf_map_lookup_elem(&high_prio_cgroups, &cgroup_id) != NULL)
		task_weight = HIGH_PRIORITY;

	/*
	 * vruntime formula:
	 *   delta_vruntime = delta_exec * (NORMAL / weight)
	 *
	 * For high-priority tasks (weight=4096):
	 *   delta_vruntime = delta_exec * 1024/4096 = delta_exec / 4
	 *
	 * They accumulate vruntime 4x slower → get 4x more CPU time.
	 */
	u64 delta_vruntime = delta_exec * NORMAL_PRIORITY / task_weight;

	p->scx.dsq_vtime += delta_vruntime;
}

/*
 * enable: Called when a task first becomes schedulable under sched_ext.
 * Clamp the task's vtime so that long-sleeping tasks don't get
 * unbounded credit (which would starve others on wake).
 */
SEC("struct_ops/mus_enable")
void BPF_PROG(mus_enable, struct task_struct *p)
{
	if (p->scx.dsq_vtime < vtime_now - slice_ns)
		p->scx.dsq_vtime = vtime_now - slice_ns;
}

/*
 * init: Scheduler initialization. Create our shared DSQ.
 */
SEC("struct_ops.s/mus_init")
s32 BPF_PROG(mus_init)
{
	return scx_bpf_create_dsq(SHARED_DSQ_ID, -1);
}

/*
 * exit: Scheduler is being unloaded. Record exit info.
 */
SEC("struct_ops/mus_exit")
void BPF_PROG(mus_exit, struct scx_exit_info *ei)
{
	/* Store exit info for userspace to read */
	u32 key = 0;
	struct user_exit_info *uei;

	uei = bpf_map_lookup_elem(&uei_data, &key);
	if (uei) {
		uei->kind = ei->kind;
		uei->reason = ei->exit_code;
	}
}

/*
 * ─── Struct ops definition ───────────────────────────────────────────────────
 * This is the kernel 6.12 mainline way to define a sched_ext scheduler.
 * The SEC(".struct_ops.link") tells libbpf this is a struct_ops map that
 * should be attached (linked) to the kernel.
 */
SEC(".struct_ops.link")
struct sched_ext_ops mus_ops = {
	.select_cpu	= (void *)mus_select_cpu,
	.enqueue	= (void *)mus_enqueue,
	.dispatch	= (void *)mus_dispatch,
	.running	= (void *)mus_running,
	.stopping	= (void *)mus_stopping,
	.enable		= (void *)mus_enable,
	.init		= (void *)mus_init,
	.exit		= (void *)mus_exit,
	.name		= "mus",
};
