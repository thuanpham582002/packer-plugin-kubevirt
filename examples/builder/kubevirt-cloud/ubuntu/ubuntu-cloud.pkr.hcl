# KubeVirt Cloud Builder - Ubuntu Golden Image Example
# This example shows how to create a golden image from an Ubuntu cloud image using cloud-init

packer {
  required_plugins {
    kubevirt = {
      source  = "github.com/hashicorp/kubevirt"
      version = ">= 0.8.0"
    }
  }
}

variable "kube_config" {
  type    = string
  default = "${env("KUBECONFIG")}"
}

source "kubevirt-cloud" "ubuntu-golden" {
  # Kubernetes configuration
  kube_config   = var.kube_config
  name          = "ubuntu-22-04-golden"
  namespace     = "default"

  # Cloud image configuration - this must be a pre-existing cloud image DataVolume
  cloud_image_volume_name = "ubuntu-22-04-cloud-image"

  # VM configuration
  disk_size              = "20Gi"
  storage_class_name     = "csi-rbd-sc"
  instance_type          = "u1.medium"
  preference             = "ubuntu"

  # Cloud-init configuration - the main way to customize the golden image
  cloud_init_user_data = <<-EOT
    #cloud-config
    hostname: ubuntu-golden-image
    manage_etc_hosts: true
    fqdn: ubuntu-golden-image.local

    # Locale and timezone
    locale: en_US.UTF-8
    timezone: UTC

    # User configuration
    users:
      - name: ubuntu
        uid: 1000
        groups: [sudo, docker]
        shell: /bin/bash
        lock_passwd: false
        sudo: ALL=(ALL) NOPASSWD:ALL
        
    # Root password
    chpasswd:
      list: |
        root:root
        ubuntu:root
      expire: False

    # SSH configuration
    ssh_pwauth: true
    ssh:
      install-server: true
      emit_keys_to_device: false
      allow_pw_auth: true

    # Package installation
    packages:
      - qemu-guest-agent
      - openssh-server
      - curl
      - wget
      - vim
      - git
      - htop
      - net-tools
      - build-essential
      - software-properties-common
      - apt-transport-https
      - ca-certificates
      - gnupg
      - lsb-release
      - docker.io
      - docker-compose
      - nginx
      - python3
      - python3-pip

    # Package update and upgrade
    package_update: true
    package_upgrade: true

    # Write configuration files
    write_files:
      - path: /etc/motd
        content: |
          Welcome to Ubuntu Golden Image built with KubeVirt Packer!
          This image is ready for production use.
        permissions: "0644"

      - path: /etc/environment
        content: |
          BUILDER=packer-kubevirt-cloud
          BUILD_DATE=$(date -Iseconds)
        permissions: "0644"

      - path: /etc/docker/daemon.json
        content: |
          {
            "log-driver": "json-file",
            "log-opts": {
              "max-size": "10m",
              "max-file": "3"
            }
          }
        permissions: "0644"

    # Commands to run on first boot (before golden image cleanup)
    runcmd:
      # Debug logging to verify cloud-init execution
      - echo "=== CLOUD-INIT RUNCMD STARTED ===" > /var/log/cloud-init-debug.log
      - date >> /var/log/cloud-init-debug.log
      - whoami >> /var/log/cloud-init-debug.log
      - pwd >> /var/log/cloud-init-debug.log

      # System configuration
      - systemctl enable --now sshd
      - systemctl enable --now qemu-guest-agent
      - systemctl enable --now docker
      - systemctl enable nginx
      - usermod -aG docker ubuntu
      - echo "Configuring SSH..." >> /var/log/cloud-init-debug.log
      - sed -i 's/#PermitRootLogin prohibit-password/PermitRootLogin yes/' /etc/ssh/sshd_config
      - sed -i 's/#PasswordAuthentication yes/PasswordAuthentication yes/' /etc/ssh/sshd_config
      - systemctl restart sshd
      - pip3 install --upgrade pip

      # Verification commands
      - echo "SSH Status:" >> /var/log/cloud-init-debug.log
      - systemctl status ssh >> /var/log/cloud-init-debug.log 2>&1 || echo "SSH status check failed" >> /var/log/cloud-init-debug.log
      - echo "Docker Status:" >> /var/log/cloud-init-debug.log
      - systemctl status docker >> /var/log/cloud-init-debug.log 2>&1 || echo "Docker status check failed" >> /var/log/cloud-init-debug.log
      - echo "QEMU Guest Agent Status:" >> /var/log/cloud-init-debug.log
      - systemctl status qemu-guest-agent >> /var/log/cloud-init-debug.log 2>&1 || echo "QEMU GA status check failed" >> /var/log/cloud-init-debug.log

      - echo "=== CLOUD-INIT RUNCMD COMPLETED ===" >> /var/log/cloud-init-debug.log
      - date >> /var/log/cloud-init-debug.log
      - echo "Golden image configuration completed successfully!"

    final_message: "Ubuntu golden image setup complete! System is ready for use."
  EOT

  # Golden image settings
  golden_image_name = "ubuntu-22-04-golden-v1.0"
  auto_cleanup_cloud_init = true

  # Network configuration
  networks {
    pod {}
  }

  # VM boot wait time to allow cloud-init to complete
  boot_wait         = "15s"

  # SSH configuration for Packer to connect
  communicator      = "ssh"
  ssh_host          = "127.0.0.1"
  ssh_local_port    = 2020
  ssh_remote_port   = 22
  ssh_username      = "ubuntu"
  ssh_password      = "root"
  ssh_wait_timeout  = "20m"

  installation_wait_timeout = "15m"

  # Keep VM for debugging if needed
  keep_vm = false
}

build {
  sources = ["source.kubevirt-cloud.ubuntu-golden"]

  # Optional: Add provisioning steps to verify the golden image
  provisioner "shell" {
    inline = [
      "echo '=== Golden Image Verification ==='",
      "hostname",
      "whoami",
      "docker --version",
      "nginx -v",
      "systemctl status qemu-guest-agent --no-pager",
      "echo '=== Testing basic functionality ==='",
      "docker run --rm hello-world",
      "curl -s http://localhost || echo 'NGINX test'",
      "echo '=== Golden image ready for production! ==='"
    ]
  }

  post-processors {
    # You can add additional post-processors here if needed
    # For example, to push the golden image to a registry
  }
}
