/* SPDX-License-Identifier: GPL-2.0 */
/*
 * SCX_MUS — Shared interface between BPF and userspace.
 *
 * This header defines constants and structures shared between the BPF
 * scheduler (main.bpf.c) and the userspace loader (runner.c).
 */
#ifndef __INTF_H
#define __INTF_H

#define MAX(x, y) ((x) > (y) ? (x) : (y))
#define MIN(x, y) ((x) < (y) ? (x) : (y))

/*
 * User Exit Info — matches the BPF map structure so userspace can
 * read the scheduler's exit reason after it's unloaded.
 */
struct user_exit_info {
	int		kind;
	long long	reason;
	char		msg[128];
};

#endif /* __INTF_H */
