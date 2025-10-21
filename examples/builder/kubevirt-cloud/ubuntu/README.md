# KubeVirt Cloud Builder Examples

This directory contains examples for using the new `kubevirt-cloud` builder to create golden images from cloud images.

## Quick Start

### 1. Create Cloud Image DataVolume

First, create a DataVolume containing a cloud image:

```bash
kubectl apply -f cloud-image-dv.yaml
```

This creates a DataVolume named `ubuntu-22-04-cloud-image` from the Ubuntu 22.04 cloud image.

### 2. Run Packer Build

```bash
packer build ubuntu-cloud.pkr.hcl
```

This will:
1. Validate the cloud image DataVolume
2. Create cloud-init Secret with configuration
3. Start a VM using the cloud image as root disk
4. Wait for cloud-init to complete
5. Stop the VM
6. Create a golden image DataVolume from the VM's disk
7. Clean up temporary resources

## Cloud Image vs ISO Builder

| Feature | `kubevirt-iso` Builder | `kubevirt-cloud` Builder |
|---------|-----------------------|---------------------------|
| **Source** | Installation ISO | Pre-installed cloud image |
| **Boot Process** | Interactive installation | Direct boot |
| **Configuration** | Boot commands + kickstart | Cloud-init |
| **Installation Time** | Slow (full OS install) | Fast (already installed) |
| **Use Case** | Custom OS installations | Golden images from cloud images |

## Key Differences

### No Boot Commands Needed
```hcl
# kubevirt-iso (ISO builder)
boot_command = [
  "<up>e",
  " inst.ks=hd:LABEL=OEMDRV:/ks.cfg",
  "<leftCtrlOn>x<leftCtrlOff>"
]

# kubevirt-cloud (cloud builder)
# No boot_command needed!
```

### Cloud-init First Class
```hcl
# kubevirt-cloud builder
cloud_init_user_data = <<-EOT
  #cloud-config
  packages: [nginx, docker.io]
  users:
    - name: ubuntu
      groups: [sudo, docker]
EOT
```

### Automatic Cleanup
The cloud builder automatically cleans cloud-init state for golden image reuse:

- Removes cloud-init logs and instance data
- Cleans temporary files
- Optimizes filesystem
- Makes the image ready for reuse

## Using the Golden Image

After building, you can use the golden image like any other DataVolume:

```hcl
source "kubevirt-cloud" "vm-from-golden" {
  name                   = "vm-from-golden"
  cloud_image_volume_name = "ubuntu-22-04-golden-v1.0"  # The golden image
  # ... other configuration

  # Note: No cloud-init needed for basic VMs from golden image
}
```

## Best Practices

### 1. Keep Golden Images Minimal
- Install only essential packages
- Use configuration management for application-specific setup
- Avoid storing sensitive data in golden images

### 2. Use Appropriate Sizing
- Start with reasonable disk size (10-20GB)
- Configure enough memory for package installation
- Use appropriate instance types

### 3. Security
- Include SSH keys instead of passwords
- Remove temporary users and credentials
- Update packages before creating golden image

### 4. Validation
- Test the golden image thoroughly
- Verify all services start correctly
- Check network connectivity

## Troubleshooting

### Common Issues

1. **DataVolume not found**: Ensure the cloud image DataVolume exists and is in `Succeeded` state
2. **Cloud-init fails**: Check cloud-init syntax and network connectivity
3. **SSH connection fails**: Verify SSH keys and user configuration
4. **Boot failures**: Ensure using cloud image, not ISO

### Debug Mode

Set `keep_vm = true` to keep the VM for debugging:

```hcl
keep_vm = true
```

This allows you to connect to the VM and troubleshoot issues manually.