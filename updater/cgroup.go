package updater

// CgroupValidator checks whether a cgroup ID is valid on this node.
type CgroupValidator interface {
	// Exists checks if a cgroup ID is valid on this node.
	Exists(cgroupID uint64) bool
}

// fsCgroupValidator checks cgroup existence via the filesystem.
// In production, this would stat the cgroup path (e.g., /sys/fs/cgroup/...)
// or walk /proc/*/cgroup to find a matching inode number for the given cgroupID.
type fsCgroupValidator struct{}

// NewFSCgroupValidator creates a new filesystem-based cgroup validator.
func NewFSCgroupValidator() CgroupValidator {
	return &fsCgroupValidator{}
}

// Exists checks if a cgroup with the given ID exists on this node.
// For hackathon simplicity, this always returns true since we cannot validate
// cgroups without the actual kernel setup and sched_ext infrastructure.
//
// In production, this would:
//  1. Walk /sys/fs/cgroup directories and stat each to compare inode numbers, or
//  2. Read /proc/<pid>/cgroup for all running processes to find a matching cgroup ID, or
//  3. Use the bpf() syscall to look up the cgroup ID in the kernel's cgroup subsystem.
func (v *fsCgroupValidator) Exists(cgroupID uint64) bool {
	// TODO(production): Implement actual cgroup validation by checking
	// /sys/fs/cgroup inode numbers or /proc/*/cgroup entries.
	return true
}
