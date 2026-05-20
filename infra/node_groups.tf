# =============================================================================
# Node Groups - Launch Template with sched_ext Support
# =============================================================================

# User data script for sched_ext kernel module and BPF filesystem setup
# AL2023 EKS nodes require MIME multipart format for user data
locals {
  node_userdata = <<-EOF
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="==BOUNDARY=="

--==BOUNDARY==
Content-Type: text/x-shellscript; charset="us-ascii"

#!/bin/bash
# Load sched_ext kernel module
modprobe sched_ext || true

# Ensure BPF filesystem is mounted
if ! mountpoint -q /sys/fs/bpf; then
  mount -t bpf bpf /sys/fs/bpf
fi
chmod 755 /sys/fs/bpf

# Install bpftool
dnf install -y bpftool || true

# Create BPF map directory for QUACK scheduler
mkdir -p /sys/fs/bpf

--==BOUNDARY==--
  EOF
}

resource "aws_launch_template" "nodes" {
  name_prefix = "${var.cluster_name}-nodes-"

  image_id = var.custom_ami_id != "" ? var.custom_ami_id : null

  block_device_mappings {
    device_name = "/dev/xvda"

    ebs {
      volume_size = var.node_disk_size
      volume_type = "gp3"
    }
  }

  user_data = base64encode(local.node_userdata)

  tag_specifications {
    resource_type = "instance"

    tags = {
      Name      = "${var.cluster_name}-node"
      Component = "compute"
    }
  }

  tags = {
    Name      = "${var.cluster_name}-launch-template"
    Component = "compute"
  }
}

# =============================================================================
# Managed Node Group
# =============================================================================

resource "aws_eks_node_group" "main" {
  cluster_name    = aws_eks_cluster.main.name
  node_group_name = "${var.cluster_name}-nodes"
  node_role_arn   = aws_iam_role.node_group.arn

  subnet_ids = [
    aws_subnet.private_a.id,
    aws_subnet.private_b.id,
  ]

  ami_type       = var.custom_ami_id == "" ? "AL2023_x86_64_STANDARD" : "CUSTOM"
  instance_types = var.node_instance_types

  scaling_config {
    min_size     = var.node_min_size
    desired_size = var.node_desired_size
    max_size     = var.node_max_size
  }

  launch_template {
    id      = aws_launch_template.nodes.id
    version = aws_launch_template.nodes.latest_version
  }

  labels = {
    "scheduler-capable" = "true"
  }

  taint {
    key    = "scheduler"
    value  = "sched-ext"
    effect = "NO_SCHEDULE"
  }

  tags = {
    Name      = "${var.cluster_name}-node-group"
    Component = "compute"
  }

  depends_on = [
    aws_iam_role_policy_attachment.node_worker_policy,
    aws_iam_role_policy_attachment.node_cni_policy,
    aws_iam_role_policy_attachment.node_registry_policy,
  ]
}
