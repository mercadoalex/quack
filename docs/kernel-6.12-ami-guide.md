# Building a Custom EKS AMI with Kernel 6.12 + sched_ext

## Overview

This guide documents the complete process of building a custom Amazon Linux 2023 EKS AMI with kernel 6.12 and sched_ext support. This was a hard-won process with multiple failed attempts — this document captures what actually works.

## Why This Is Needed

- **sched_ext** (extensible scheduler class) was merged in Linux 6.12 (October 2024)
- AWS EKS AMIs ship with kernel 6.1 (AL2023) — too old for sched_ext
- No cloud provider offers managed Kubernetes nodes with kernel 6.12+ as of May 2026
- The QUACK project requires sched_ext to run its custom BPF scheduler

## Key Learnings (What Failed and Why)

### Attempt 1: Packer with `make install`
**Failed:** `make install` tries to use LILO bootloader which doesn't exist on AL2023.

### Attempt 2: Packer with `grubby --set-default`
**Failed:** `grubby --set-default /boot/vmlinuz-6.12.0` errors with "The param is incorrect" because the boot entry doesn't exist yet.

### Attempt 3: Packer with `grubby --add-kernel` (no `--copy-default`)
**Failed:** Boot entry was incomplete — missing kernel args (console, root UUID, etc.)

### Attempt 4: Packer with `grubby --add-kernel --copy-default --make-default`
**Partially worked:** Kernel 6.12 was set as default, but after reboot the instance had no network. ENA driver was compiled as a module but not loaded during boot.

### Attempt 5: Packer with ENA built-in + disabled DEBUG_INFO_DWARF5
**Failed:** Disabling DWARF5 also disabled DEBUG_INFO_BTF, which is a dependency of CONFIG_SCHED_CLASS_EXT. The config option was silently dropped by `make olddefconfig`.

### Attempt 6: Packer with ENA built-in + BTF enabled
**Failed:** Disk space — `/tmp` is a tmpfs (RAM) with only 7.8 GiB. BTF-enabled kernel build exceeds this.

### Attempt 7 (SUCCESS): Interactive EC2 with ENA built-in + BTF + build on EBS
**Worked!** Built on the real EBS filesystem (100 GiB), kept BTF enabled, compiled ENA as built-in.

## What Actually Works

### Critical Kernel Config Options

```
CONFIG_SCHED_CLASS_EXT=y      # sched_ext (the goal)
CONFIG_BPF=y                  # BPF support
CONFIG_BPF_SYSCALL=y          # BPF syscall (dependency)
CONFIG_BPF_JIT=y              # BPF JIT (dependency)
CONFIG_DEBUG_INFO=y           # Debug info (dependency of BTF)
CONFIG_DEBUG_INFO_BTF=y       # BTF (dependency of sched_ext!)
CONFIG_NET_VENDOR_AMAZON=y    # Amazon network drivers
CONFIG_ENA_ETHERNET=y         # ENA driver BUILT-IN (not module!)
```

### What NOT to do

```
# DO NOT disable these — they break BTF which breaks sched_ext:
# scripts/config --disable CONFIG_DEBUG_INFO_DWARF5
# scripts/config --disable CONFIG_DEBUG_INFO_DWARF_TOOLCHAIN_DEFAULT
# scripts/config --set-val CONFIG_DEBUG_INFO_REDUCED y
```

### grubby command (the exact syntax that works)

```bash
sudo grubby --add-kernel=/boot/vmlinuz-6.12.0 \
  --initrd=/boot/initramfs-6.12.0.img \
  --title="Amazon Linux (6.12.0-sched_ext)" \
  --copy-default \
  --make-default
```

The `--copy-default` flag is essential — it copies kernel args (console, root UUID, selinux, etc.) from the existing boot entry.

### Build location

**DO NOT build in /tmp** — it's a tmpfs (RAM disk, ~8 GiB). Build in the home directory or any EBS-backed path. The BTF-enabled kernel build needs ~15-20 GiB of space.

## Complete Step-by-Step Procedure

### Prerequisites

- AWS account with EC2 access
- Key pair for SSH
- Default VPC (or specify VPC/subnet)
- 100 GiB EBS volume (for kernel compilation)

### Step 1: Launch Base Instance

```bash
# Create SSH key
aws ec2 create-key-pair --key-name quack-debug \
  --query 'KeyMaterial' --output text \
  --region us-east-2 --profile experiment > ~/.ssh/quack-debug.pem
chmod 400 ~/.ssh/quack-debug.pem

# Find latest AL2023 EKS AMI (k8s 1.32)
AMI_ID=$(aws ec2 describe-images --owners 602401143452 \
  --filters "Name=name,Values=amazon-eks-node-al2023-x86_64-standard-1.32-*" \
  --query 'sort_by(Images, &CreationDate)[-1].ImageId' \
  --output text --region us-east-2 --profile experiment)
echo "Base AMI: $AMI_ID"

# Launch instance
INSTANCE_ID=$(aws ec2 run-instances \
  --image-id $AMI_ID \
  --instance-type m5.xlarge \
  --key-name quack-debug \
  --region us-east-2 \
  --profile experiment \
  --block-device-mappings '[{"DeviceName":"/dev/xvda","Ebs":{"VolumeSize":100,"VolumeType":"gp3"}}]' \
  --associate-public-ip-address \
  --tag-specifications 'ResourceType=instance,Tags=[{Key=Name,Value=quack-kernel-debug}]' \
  --query 'Instances[0].InstanceId' \
  --output text)
echo "Instance: $INSTANCE_ID"

# Allow SSH
aws ec2 authorize-security-group-ingress --group-name default \
  --protocol tcp --port 22 --cidr 0.0.0.0/0 \
  --region us-east-2 --profile experiment 2>/dev/null || true

# Wait and get IP
sleep 30
IP=$(aws ec2 describe-instances --instance-ids $INSTANCE_ID \
  --query 'Reservations[0].Instances[0].PublicIpAddress' \
  --output text --region us-east-2 --profile experiment)
echo "IP: $IP"

# SSH in
ssh -i ~/.ssh/quack-debug.pem ec2-user@$IP
```

### Step 2: Install Build Dependencies

```bash
sudo dnf install -y gcc make flex bison openssl-devel \
  elfutils-libelf-devel bc perl dwarves ncurses-devel wget tar xz
```

### Step 3: Download and Configure Kernel

```bash
# Download kernel 6.12 to HOME (NOT /tmp!)
cd ~
wget https://cdn.kernel.org/pub/linux/kernel/v6.x/linux-6.12.tar.xz
tar xf linux-6.12.tar.xz
cd linux-6.12

# Start from running kernel config
cp /boot/config-$(uname -r) .config

# Enable sched_ext and its dependencies
scripts/config --enable CONFIG_BPF
scripts/config --enable CONFIG_BPF_SYSCALL
scripts/config --enable CONFIG_BPF_JIT
scripts/config --enable CONFIG_DEBUG_INFO
scripts/config --enable CONFIG_DEBUG_INFO_BTF
scripts/config --enable CONFIG_SCHED_CLASS_EXT

# ENA as built-in (CRITICAL for EC2 networking)
scripts/config --set-val CONFIG_NET_VENDOR_AMAZON y
scripts/config --set-val CONFIG_ENA_ETHERNET y

# Apply config
make olddefconfig

# VERIFY all three are set
grep CONFIG_SCHED_CLASS_EXT .config   # Must show =y
grep CONFIG_DEBUG_INFO_BTF .config    # Must show =y
grep CONFIG_ENA_ETHERNET .config      # Must show =y
```

**If CONFIG_SCHED_CLASS_EXT is missing**, it means a dependency is not met. Check:
- `CONFIG_BPF_SYSCALL=y`
- `CONFIG_BPF_JIT=y`
- `CONFIG_DEBUG_INFO_BTF=y`

All three must be `=y` for sched_ext to be available.

### Step 4: Build Kernel (~25 minutes)

```bash
make -j$(nproc)
```

### Step 5: Install Kernel

```bash
sudo make modules_install
sudo cp arch/x86/boot/bzImage /boot/vmlinuz-6.12.0
sudo cp System.map /boot/System.map-6.12.0
sudo cp .config /boot/config-6.12.0

# Generate initramfs with ENA driver (belt and suspenders)
sudo dracut --force --add-drivers "ena" /boot/initramfs-6.12.0.img 6.12.0

# Add boot entry (--copy-default is CRITICAL)
sudo grubby --add-kernel=/boot/vmlinuz-6.12.0 \
  --initrd=/boot/initramfs-6.12.0.img \
  --title="Amazon Linux (6.12.0-sched_ext)" \
  --copy-default \
  --make-default

# Verify
sudo grubby --default-kernel
# Should show: /boot/vmlinuz-6.12.0
```

### Step 6: Reboot and Verify

```bash
sudo reboot
```

Wait 30-60 seconds (SSH may show "Connection refused" briefly — that's normal, sshd is starting). Then:

```bash
ssh -i ~/.ssh/quack-debug.pem ec2-user@$IP

# Verify kernel
uname -r
# Expected: 6.12.0

# Verify sched_ext
ls /sys/kernel/sched_ext/
# Expected: enable_seq  hotplug_seq  nr_rejected  state  switch_all

# Verify config
grep SCHED_CLASS_EXT /boot/config-$(uname -r)
# Expected: CONFIG_SCHED_CLASS_EXT=y
```

### Step 7: Create AMI

From your local machine (not the instance):

```bash
AMI_ID=$(aws ec2 create-image \
  --instance-id $INSTANCE_ID \
  --name "quack-eks-scx-node-$(date +%s)" \
  --description "EKS node with kernel 6.12 + sched_ext + ENA built-in" \
  --region us-east-2 \
  --profile experiment \
  --query 'ImageId' \
  --output text)
echo "AMI: $AMI_ID"

# Wait for AMI to be available (~5 min)
aws ec2 wait image-available --image-ids $AMI_ID --region us-east-2 --profile experiment
echo "AMI ready!"
```

### Step 8: Cleanup Debug Instance

```bash
aws ec2 terminate-instances --instance-ids $INSTANCE_ID --region us-east-2 --profile experiment
aws ec2 delete-key-pair --key-name quack-debug --region us-east-2 --profile experiment
rm ~/.ssh/quack-debug.pem
aws ec2 revoke-security-group-ingress --group-name default \
  --protocol tcp --port 22 --cidr 0.0.0.0/0 \
  --region us-east-2 --profile experiment
```

### Step 9: Deploy EKS with Custom AMI

```bash
cd infra
terraform apply -var 'custom_ami_id=<AMI_ID>'
```

## Using the AMI with EKS

The AMI is based on the AL2023 EKS-optimized AMI, so it has `nodeadm` pre-installed. For self-managed nodes, pass the NodeConfig as user data:

```yaml
---
apiVersion: node.eks.aws/v1alpha1
kind: NodeConfig
spec:
  cluster:
    name: quack-eks
    apiServerEndpoint: <EKS_ENDPOINT>
    certificateAuthority: <EKS_CA>
    cidr: <SERVICE_CIDR>
  kubelet:
    config:
      clusterDNS:
        - 172.20.0.10
    flags:
      - --node-labels=scheduler-capable=true
```

## AMI Details

| Property | Value |
|----------|-------|
| AMI ID | ami-050d60469a0ca94cf |
| Base AMI | amazon-eks-node-al2023-x86_64-standard-1.32 |
| Kernel | 6.12.0 |
| sched_ext | CONFIG_SCHED_CLASS_EXT=y |
| ENA | Built-in (CONFIG_ENA_ETHERNET=y) |
| BTF | CONFIG_DEBUG_INFO_BTF=y |
| Region | us-east-2 (Ohio) |
| Instance type used for build | m5.xlarge |
| Build time | ~25 minutes |
| Disk required | 100 GiB (for compilation) |

## Troubleshooting

| Symptom | Cause | Fix |
|---------|-------|-----|
| SSH times out after reboot | ENA not loading | Compile ENA as built-in (`=y` not `=m`) |
| CONFIG_SCHED_CLASS_EXT missing from config | CONFIG_DEBUG_INFO_BTF not enabled | Enable DEBUG_INFO and DEBUG_INFO_BTF |
| "No space left on device" during build | Building in /tmp (tmpfs) | Build in home directory (EBS-backed) |
| grubby "param incorrect" | Boot entry doesn't exist | Use `--add-kernel` with `--copy-default` |
| Kernel boots but falls back to 6.1 | grubby didn't set default | Use `--make-default` flag |
| "Connection refused" on SSH | sshd still starting | Wait 30 more seconds, retry |
