# =============================================================================
# Packer Template: EKS Node with sched_ext kernel support
# Builds a custom AMI based on AL2023 with kernel 6.12+ for sched_ext
# =============================================================================

packer {
  required_plugins {
    amazon = {
      version = ">= 1.2.0"
      source  = "github.com/hashicorp/amazon"
    }
  }
}

variable "aws_region" {
  type    = string
  default = "us-east-2"
}

variable "instance_type" {
  type    = string
  default = "m5.xlarge"
}

variable "ami_name_prefix" {
  type    = string
  default = "quack-eks-scx-node"
}

# Find the latest AL2023 EKS-optimized AMI as base
data "amazon-ami" "al2023_eks" {
  filters = {
    name                = "amazon-eks-node-al2023-x86_64-standard-1.29-*"
    virtualization-type = "hvm"
    root-device-type    = "ebs"
  }
  most_recent = true
  owners      = ["602401143452"] # Amazon EKS AMI account
  region      = var.aws_region
}

source "amazon-ebs" "scx_node" {
  ami_name      = "${var.ami_name_prefix}-{{timestamp}}"
  instance_type = var.instance_type
  region        = var.aws_region
  source_ami    = data.amazon-ami.al2023_eks.id

  ssh_username = "ec2-user"

  ami_description = "EKS node with kernel 6.12+ for sched_ext support"

  tags = {
    Name        = "${var.ami_name_prefix}"
    Project     = "quack"
    Kernel      = "6.12+"
    SchedExt    = "enabled"
    ManagedBy   = "packer"
  }

  launch_block_device_mappings {
    device_name           = "/dev/xvda"
    volume_size           = 50
    volume_type           = "gp3"
    delete_on_termination = true
  }
}

build {
  sources = ["source.amazon-ebs.scx_node"]

  # Install kernel build dependencies
  provisioner "shell" {
    inline = [
      "sudo dnf install -y gcc make flex bison openssl-devel elfutils-libelf-devel bc perl dwarves ncurses-devel wget tar xz",
      "sudo dnf install -y libbpf-devel bpftool",
    ]
  }

  # Download and compile kernel 6.12 with sched_ext enabled
  provisioner "shell" {
    inline = [
      "cd /tmp",
      "wget https://cdn.kernel.org/pub/linux/kernel/v6.x/linux-6.12.tar.xz",
      "tar xf linux-6.12.tar.xz",
      "cd linux-6.12",

      # Start from the current running config
      "cp /boot/config-$(uname -r) .config",

      # Enable sched_ext
      "scripts/config --enable CONFIG_SCHED_CLASS_EXT",
      "scripts/config --enable CONFIG_BPF",
      "scripts/config --enable CONFIG_BPF_SYSCALL",
      "scripts/config --enable CONFIG_BPF_JIT",
      "scripts/config --enable CONFIG_DEBUG_INFO_BTF",

      # Build the kernel (this takes ~20-30 min on m5.xlarge)
      "make olddefconfig",
      "make -j$(nproc)",
      "sudo make modules_install",
      "sudo make install",

      # Set the new kernel as default
      "sudo grubby --set-default /boot/vmlinuz-6.12.0",

      # Clean up build artifacts to reduce AMI size
      "cd /tmp && rm -rf linux-6.12*",
    ]
  }

  # Ensure BPF filesystem is mounted on boot
  provisioner "shell" {
    inline = [
      "echo 'bpf /sys/fs/bpf bpf defaults 0 0' | sudo tee -a /etc/fstab",
      "sudo mkdir -p /sys/fs/bpf",
    ]
  }

  # Install bpftool and verify
  provisioner "shell" {
    inline = [
      "sudo dnf install -y bpftool || true",
      "echo 'Custom AMI build complete. Kernel 6.12 with sched_ext will be active after reboot.'",
    ]
  }
}
