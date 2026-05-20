#!/bin/bash
# =============================================================================
# QUACK Full Teardown Script
# Destroys all infrastructure AND cleans up the custom AMI
# =============================================================================
set -e

AWS_PROFILE="${AWS_PROFILE:-experiment}"
AWS_REGION="${AWS_REGION:-us-east-2}"
AMI_NAME_PREFIX="${AMI_NAME_PREFIX:-quack-eks-scx-node}"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

log() { echo -e "${GREEN}[QUACK]${NC} $1"; }
warn() { echo -e "${YELLOW}[WARN]${NC} $1"; }

echo "============================================="
echo "  🦆 QUACK Full Teardown"
echo "============================================="
echo ""

# Step 1: Terraform destroy
log "Step 1: Destroying Terraform infrastructure..."
cd infra
terraform destroy -auto-approve
cd ..

# Step 2: Delete custom AMIs
log "Step 2: Cleaning up custom AMIs..."
AMI_IDS=$(aws ec2 describe-images \
  --owners self \
  --filters "Name=name,Values=${AMI_NAME_PREFIX}*" \
  --query 'Images[].ImageId' \
  --output text \
  --region "$AWS_REGION" \
  --profile "$AWS_PROFILE" 2>/dev/null)

if [ -n "$AMI_IDS" ] && [ "$AMI_IDS" != "None" ]; then
  for AMI_ID in $AMI_IDS; do
    log "Deregistering AMI: $AMI_ID"

    # Get associated snapshots before deregistering
    SNAP_IDS=$(aws ec2 describe-images \
      --image-ids "$AMI_ID" \
      --query 'Images[].BlockDeviceMappings[].Ebs.SnapshotId' \
      --output text \
      --region "$AWS_REGION" \
      --profile "$AWS_PROFILE" 2>/dev/null)

    # Deregister the AMI
    aws ec2 deregister-image \
      --image-id "$AMI_ID" \
      --region "$AWS_REGION" \
      --profile "$AWS_PROFILE"

    # Delete associated snapshots
    for SNAP_ID in $SNAP_IDS; do
      if [ -n "$SNAP_ID" ] && [ "$SNAP_ID" != "None" ]; then
        log "Deleting snapshot: $SNAP_ID"
        aws ec2 delete-snapshot \
          --snapshot-id "$SNAP_ID" \
          --region "$AWS_REGION" \
          --profile "$AWS_PROFILE" 2>/dev/null || true
      fi
    done
  done
  log "Custom AMIs cleaned up."
else
  log "No custom AMIs found."
fi

# Step 3: Optionally delete state bucket (commented out for safety)
# warn "To also delete the Terraform state bucket, run:"
# echo "  aws s3 rb s3://quack-terraform-state-340341089363 --force --region $AWS_REGION --profile $AWS_PROFILE"
# echo "  aws dynamodb delete-table --table-name quack-terraform-locks --region $AWS_REGION --profile $AWS_PROFILE"

echo ""
log "============================================="
log "  🦆 Teardown complete! No resources running."
log "============================================="
