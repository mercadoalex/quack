# Kernel 6.12 + EKS Debug Notes

## Problem Summary

We need kernel 6.12+ on EKS worker nodes for sched_ext support. EKS managed node groups don't work with custom kernels because they control the AMI lifecycle. We're using **self-managed EC2 nodes** (Auto Scaling Group) that join the EKS cluster.

## What We Proved Works

1. ✅ Kernel 6.12 compiles successfully on AL2023 EKS AMI (m5.xlarge, 100 GiB disk)
2. ✅ `grubby --add-kernel --copy-default --make-default` sets kernel 6.12 as default
3. ✅ `CONFIG_SCHED_CLASS_EXT` enabled in kernel config
4. ✅ ENA driver compiles (as module)
5. ✅ Instance boots with kernel 6.12 after reboot

## What Failed

After reboot with kernel 6.12, the instance has **no network connectivity** (SSH times out). The ENA network driver is not loading during boot.

**Root cause:** `dracut` generated the initramfs but didn't include the `ena.ko` module. Without ENA, the instance has no network interface on EC2.

## Fix for Next Attempt

### Option A: Force ENA into initramfs (quick fix)

Replace the dracut command with:
```bash
sudo dracut --force --add-drivers "ena" /boot/initramfs-6.12.0.img 6.12.0
```

### Option B: Compile ENA as built-in (bulletproof fix)

Add this before `make olddefconfig`:
```bash
scripts/config --set-val CONFIG_ENA_ETHERNET y
scripts/config --set-val CONFIG_NET_VENDOR_AMAZON y
```

This bakes ENA directly into the kernel binary — no module loading needed at boot.

### Option C: Both (recommended)

Do Option B (built-in ENA) AND Option A (force into initramfs as backup).

## Full Procedure for Tomorrow

### Step 1: Launch debug instance
```bash
aws ec2 create-key-pair --key-name quack-debug --query 'KeyMaterial' --output text --region us-east-2 --profile experiment > ~/.ssh/quack-debug.pem
chmod 400 ~/.ssh/quack-debug.pem

aws ec2 run-instances \
  --image-id ami-0e950f25f9676f783 \
  --instance-type m5.xlarge \
  --key-name quack-debug \
  --region us-east-2 \
  --profile experiment \
  --block-device-mappings '[{"DeviceName":"/dev/xvda","Ebs":{"VolumeSize":100,"VolumeType":"gp3"}}]' \
  --associate-public-ip-address \
  --tag-specifications 'ResourceType=instance,Tags=[{Key=Name,Value=quack-kernel-debug}]' \
  --query 'Instances[0].InstanceId' \
  --output text

# Allow SSH
aws ec2 authorize-security-group-ingress --group-name default --protocol tcp --port 22 --cidr 0.0.0.0/0 --region us-east-2 --profile experiment 2>/dev/null || true

# Get IP (wait 30s after launch)
aws ec2 describe-instances --filters "Name=tag:Name,Values=quack-kernel-debug" "Name=instance-state-name,Values=running" --query 'Reservations[0].Instances[0].PublicIpAddress' --output text --region us-east-2 --profile experiment
```

### Step 2: SSH in and build kernel
```bash
ssh -i ~/.ssh/quack-debug.pem ec2-user@<IP>

# Install deps
sudo dnf install -y gcc make flex bison openssl-devel elfutils-libelf-devel bc perl dwarves ncurses-devel wget tar xz

# Download kernel
cd /tmp
wget https://cdn.kernel.org/pub/linux/kernel/v6.x/linux-6.12.tar.xz
tar xf linux-6.12.tar.xz
cd linux-6.12

# Configure
cp /boot/config-$(uname -r) .config
scripts/config --enable CONFIG_SCHED_CLASS_EXT
scripts/config --enable CONFIG_BPF
scripts/config --enable CONFIG_BPF_SYSCALL
scripts/config --enable CONFIG_BPF_JIT
scripts/config --enable CONFIG_DEBUG_INFO_BTF
scripts/config --disable CONFIG_DEBUG_INFO_DWARF5
scripts/config --disable CONFIG_DEBUG_INFO_DWARF_TOOLCHAIN_DEFAULT
scripts/config --set-val CONFIG_DEBUG_INFO_REDUCED y
# FIX: Compile ENA as built-in
scripts/config --set-val CONFIG_NET_VENDOR_AMAZON y
scripts/config --set-val CONFIG_ENA_ETHERNET y
make olddefconfig

# Verify ENA is built-in (should show y, not m)
grep CONFIG_ENA_ETHERNET .config

# Build (~25 min)
make -j$(nproc)
```

### Step 3: Install kernel with ENA fix
```bash
sudo make modules_install
sudo cp arch/x86/boot/bzImage /boot/vmlinuz-6.12.0
sudo cp System.map /boot/System.map-6.12.0
sudo cp .config /boot/config-6.12.0

# Generate initramfs WITH ENA forced in (belt and suspenders)
sudo dracut --force --add-drivers "ena" /boot/initramfs-6.12.0.img 6.12.0

# Add to grub
sudo grubby --add-kernel=/boot/vmlinuz-6.12.0 \
  --initrd=/boot/initramfs-6.12.0.img \
  --title="Amazon Linux (6.12.0-sched_ext)" \
  --copy-default \
  --make-default

# Verify
sudo grubby --default-kernel
# Should show: /boot/vmlinuz-6.12.0
```

### Step 4: Reboot and verify
```bash
sudo reboot
# Wait 30-60 seconds, then SSH back in
ssh -i ~/.ssh/quack-debug.pem ec2-user@<IP>

# Verify kernel
uname -r
# Should show: 6.12.0

# Verify sched_ext
grep SCHED_CLASS_EXT /boot/config-$(uname -r)
# Should show: CONFIG_SCHED_CLASS_EXT=y

# Verify BPF
ls /sys/fs/bpf
```

### Step 5: If kernel 6.12 boots with network — snapshot as AMI
```bash
# From your Mac (not the instance):
aws ec2 create-image \
  --instance-id <INSTANCE_ID> \
  --name "quack-eks-scx-node-$(date +%s)" \
  --description "EKS node with kernel 6.12 + sched_ext" \
  --region us-east-2 \
  --profile experiment \
  --query 'ImageId' \
  --output text
```

### Step 6: Use AMI in Terraform (self-managed nodes)
```bash
cd infra
terraform apply -var 'custom_ami_id=<AMI_ID>'
```

### Step 7: Verify nodes join EKS
The user data passes NodeConfig YAML to nodeadm. Nodes should join automatically.

## nodeadm User Data Format (for self-managed nodes)

```yaml
---
apiVersion: node.eks.aws/v1alpha1
kind: NodeConfig
spec:
  cluster:
    name: quack-eks
    apiServerEndpoint: <from terraform output>
    certificateAuthority: <from terraform output>
    cidr: <service CIDR>
  kubelet:
    config:
      clusterDNS:
        - 172.20.0.10
    flags:
      - --node-labels=scheduler-capable=true
```

## Cleanup Commands

```bash
# Terminate debug instance
aws ec2 terminate-instances --instance-ids <INSTANCE_ID> --region us-east-2 --profile experiment

# Delete key pair
aws ec2 delete-key-pair --key-name quack-debug --region us-east-2 --profile experiment
rm ~/.ssh/quack-debug.pem

# Delete AMI when done
aws ec2 deregister-image --image-id <AMI_ID> --region us-east-2 --profile experiment
# Find and delete snapshot
aws ec2 describe-snapshots --owner-ids self --filters "Name=description,Values=*<AMI_ID>*" --region us-east-2 --profile experiment --query 'Snapshots[].SnapshotId' --output text
aws ec2 delete-snapshot --snapshot-id <SNAP_ID> --region us-east-2 --profile experiment

# Revoke SSH
aws ec2 revoke-security-group-ingress --group-name default --protocol tcp --port 22 --cidr 0.0.0.0/0 --region us-east-2 --profile experiment
```

## Key Learnings

1. `grubby --copy-default` is required — without it, the boot entry is incomplete
2. ENA must be built-in (`=y`) or explicitly added to initramfs with `--add-drivers "ena"`
3. EKS managed node groups don't work with custom AMIs that change the kernel — use self-managed ASG
4. nodeadm (not bootstrap.sh) is required for AL2023 EKS AMIs — pass NodeConfig YAML as user data
5. 100 GiB disk needed for kernel compilation
