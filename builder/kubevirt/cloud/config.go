// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:generate packer-sdc struct-markdown
//go:generate packer-sdc mapstructure-to-hcl2 -type Config,Network,NetworkSource,PodNetwork,MultusNetwork

package cloud

import (
	"fmt"
	"os"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/common"
	"github.com/hashicorp/packer-plugin-sdk/communicator"
	"github.com/hashicorp/packer-plugin-sdk/template/config"
)

// Network represents a network type and a resource that should be connected to the VM.
// Source: https://kubevirt.io/api-reference/v1.6.0/definitions.html#_v1_network
type Network struct {
	// Network name.
	// Must be a DNS_LABEL and unique within the VM.
	// More info: https://kubernetes.io/docs/concepts/overview/working-with-objects/names/#names
	Name string `mapstructure:"name"`

	// NetworkSource represents the network type and the source interface that should be connected to the VM.
	// Defaults to Pod, if no type is specified.
	NetworkSource `mapstructure:",squash"`
}

// Represents the source resource that will be connected to the VM.
// Only one of its members may be specified.
type NetworkSource struct {
	Pod    *PodNetwork    `mapstructure:"pod"`
	Multus *MultusNetwork `mapstructure:"multus"`
}

// Represents the stock pod network interface.
// Source: https://kubevirt.io/api-reference/v1.6.0/definitions.html#_v1_podnetwork
type PodNetwork struct {
	// CIDR for VM network.
	// Default 10.0.2.0/24 if not specified.
	VMNetworkCIDR string `mapstructure:"vmNetworkCIDR,omitempty"`

	// IPv6 CIDR for the VM network.
	// Defaults to fd10:0:2::/120 if not specified.
	VMIPv6NetworkCIDR string `mapstructure:"vmIPv6NetworkCIDR,omitempty"`
}

// Represents the multus CNI network.
// Source: https://kubevirt.io/api-reference/v1.6.0/definitions.html#_v1_multusnetwork
type MultusNetwork struct {
	// References to a NetworkAttachmentDefinition CRD object. Format:
	// <networkName>, <namespace>/<networkName>. If namespace is not
	// specified, VMI namespace is assumed.
	NetworkName string `mapstructure:"networkName"`

	// Select the default network and add it to the
	// multus-cni.io/default-network annotation.
	Default bool `mapstructure:"default,omitempty"`
}

type Config struct {
	common.PackerConfig `mapstructure:",squash"`

	// KubeConfig is the path to the kubeconfig file.
	KubeConfig string `mapstructure:"kube_config" required:"true"`
	// Name is the name of the VM.
	Name string `mapstructure:"name" required:"true"`
	// Namespace is the namespace in which to create the VM.
	Namespace string `mapstructure:"namespace" required:"true"`
	// CloudImageVolumeName is the name of the DataVolume resource that contains the cloud image.
	// This DataVolume must already exist in the namespace and should contain a cloud image
	// (Ubuntu, CentOS, etc.) rather than an installation ISO.
	CloudImageVolumeName string `mapstructure:"cloud_image_volume_name" required:"true"`
	// DiskSize is the size of the root disk of the golden image.
	DiskSize string `mapstructure:"disk_size" required:"true"`
	// StorageClassName is the name of the storage class to use for the root disk.
	// If not specified, the default storage class will be used.
	StorageClassName string `mapstructure:"storage_class_name" required:"false"`
	// InstanceType is the name of the InstanceType resource to use in the VM.
	InstanceType string `mapstructure:"instance_type" required:"false"`
	// InstanceTypeKind is the kind of the InstanceType resource to use in the VM.
	// Other supported value is "virtualmachineclusterinstancetype".
	InstanceTypeKind string `mapstructure:"instance_type_kind" required:"false"`
	// Preference is the name of the Preference resource to use in the VM.
	Preference string `mapstructure:"preference" required:"false"`
	// PreferenceKind is the kind of the Preference resource to use in the VM.
	// Other supported value is "virtualmachineclusterpreference".
	PreferenceKind string `mapstructure:"preference_kind" required:"false"`
	// Networks is a list of networks to attach to the VM.
	// If no networks are specified, a single pod network will be used.
	Networks []Network `mapstructure:"networks" required:"false"`

	// Cloud-init configuration for VM initialization
	// CloudInitUserData contains cloud-init user data for VM configuration.
	CloudInitUserData string `mapstructure:"cloud_init_user_data" required:"false"`
	// CloudInitUserDataFile is path to a file containing cloud-init user data.
	CloudInitUserDataFile string `mapstructure:"cloud_init_user_data_file" required:"false"`
	// CloudInitNetworkData contains cloud-init network configuration.
	CloudInitNetworkData string `mapstructure:"cloud_init_network_data" required:"false"`
	// CloudInitNetworkDataFile is path to a file containing network configuration.
	CloudInitNetworkDataFile string `mapstructure:"cloud_init_network_data_file" required:"false"`

	// Golden image settings
	// GoldenImageName is the name for the resulting golden image DataVolume.
	// If not specified, will use {original-name}-golden-{timestamp}.
	GoldenImageName string `mapstructure:"golden_image_name" required:"false"`
	// AutoCleanupCloudInit automatically cleans cloud-init state after configuration.
	// This is recommended for golden images to ensure they can be reused.
	AutoCleanupCloudInit bool `mapstructure:"auto_cleanup_cloud_init" required:"false"`

	// Communicator is the type of communicator to use to connect to the VM.
	// Supported values are "ssh" and "winrm".
	Communicator string `mapstructure:"communicator" required:"false"`
	// BootWait is the time to wait after VM starts before attempting to connect.
	BootWait string `mapstructure:"boot_wait" required:"false"`
	// SSHHost is the hostname or IP address to use to connect via SSH.
	SSHHost string `mapstructure:"ssh_host" required:"false"`
	// SSHLocalPort is the local port to use to connect via SSH.
	SSHLocalPort int `mapstructure:"ssh_local_port" required:"false"`
	// SSHRemotePort is the remote port to use to connect via SSH.
	SSHRemotePort int `mapstructure:"ssh_remote_port" required:"false"`
	// SSHUsername is the username to use to connect via SSH.
	SSHUsername string `mapstructure:"ssh_username" required:"false"`
	// SSHPassword is the password to use to connect via SSH.
	SSHPassword string `mapstructure:"ssh_password" required:"false"`
	// SSHPrivateKeyFile is the path to the private key file for SSH authentication.
	SSHPrivateKeyFile string `mapstructure:"ssh_private_key_file" required:"false"`
	// SSHWaitTimeout is the amount of time to wait for the SSH service to be available.
	SSHWaitTimeout time.Duration `mapstructure:"ssh_wait_timeout" required:"false"`
	// InstallationWaitTimeout is the amount of time to wait for the installation to be completed.
	InstallationWaitTimeout time.Duration `mapstructure:"installation_wait_timeout" required:"true"`

	// WinRMHost is the hostname or IP address to use to connect via WinRM.
	WinRMHost string `mapstructure:"winrm_host" required:"false"`
	// WinRMLocalPort is the local port to use to connect via WinRM.
	WinRMLocalPort int `mapstructure:"winrm_local_port" required:"false"`
	// WinRMRemotePort is the remote port to use to connect via WinRM.
	WinRMRemotePort int `mapstructure:"winrm_remote_port" required:"false"`
	// WinRMUsername is the username to use to connect via WinRM.
	WinRMUsername string `mapstructure:"winrm_username" required:"false"`
	// WinRMPassword is the password to use to connect via WinRM.
	WinRMPassword string `mapstructure:"winrm_password" required:"false"`
	// WinRMWaitTimeout is the amount of time to wait for the WinRM service to be available.
	WinRMWaitTimeout time.Duration `mapstructure:"winrm_wait_timeout" required:"false"`

	// KeepVM indicates whether to keep the temporary VM after the golden image has been created.
	// If false, the VM and all its resources will be deleted after the golden image is created.
	// If true, only the VM resource will be kept, all other resources will be deleted.
	// Default is false.
	KeepVM bool `mapstructure:"keep_vm" required:"false"`
}

func (c *Config) Prepare(raws ...interface{}) ([]string, error) {
	err := config.Decode(c, &config.DecodeOpts{
		PluginType:  "builder.kubevirt.cloud",
		Interpolate: true,
	}, raws...)
	if err != nil {
		return nil, err
	}

	// Set defaults
	if c.InstanceTypeKind == "" {
		c.InstanceTypeKind = "virtualmachineclusterinstancetype"
	}
	if c.PreferenceKind == "" {
		c.PreferenceKind = "virtualmachineclusterpreference"
	}

	// Validate networks
	for _, n := range c.Networks {
		if n.Pod != nil && n.Multus != nil {
			return nil, fmt.Errorf("network %q: only one of pod or multus can be defined", n.Name)
		}
	}

	// Validate cloud-init configuration
	if c.CloudInitUserData != "" && c.CloudInitUserDataFile != "" {
		return nil, fmt.Errorf("only one of cloud_init_user_data or cloud_init_user_data_file can be specified")
	}

	if c.CloudInitNetworkData != "" && c.CloudInitNetworkDataFile != "" {
		return nil, fmt.Errorf("only one of cloud_init_network_data or cloud_init_network_data_file can be specified")
	}

	// Read cloud-init user data from file if specified
	if c.CloudInitUserDataFile != "" {
		content, err := os.ReadFile(c.CloudInitUserDataFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read cloud_init_user_data_file %q: %w", c.CloudInitUserDataFile, err)
		}
		c.CloudInitUserData = string(content)
		c.CloudInitUserDataFile = ""
	}

	// Read cloud-init network data from file if specified
	if c.CloudInitNetworkDataFile != "" {
		content, err := os.ReadFile(c.CloudInitNetworkDataFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read cloud_init_network_data_file %q: %w", c.CloudInitNetworkDataFile, err)
		}
		c.CloudInitNetworkData = string(content)
		c.CloudInitNetworkDataFile = ""
	}

	// Validate that we have some cloud-init data
	if c.CloudInitUserData == "" {
		return nil, fmt.Errorf("cloud_init_user_data or cloud_init_user_data_file must be specified")
	}

	return nil, err
}

// getGoldenImageName returns the configured golden image name or generates a default
func (c *Config) getGoldenImageName() string {
	if c.GoldenImageName != "" {
		return c.GoldenImageName
	}
	return c.Name + "-golden"
}

// Implement interface methods
func (c *Config) GetName() string {
	return c.Name
}

func (c *Config) GetNamespace() string {
	return c.Namespace
}

func (c *Config) GetCloudInitUserData() string {
	return c.CloudInitUserData
}

func (c *Config) GetCloudInitNetworkData() string {
	return c.CloudInitNetworkData
}

func (c *Config) GetAutoCleanupCloudInit() bool {
	return c.AutoCleanupCloudInit
}

func (c *Config) GetGoldenImageName() string {
	return c.GoldenImageName
}

func (c *Config) GetDiskSize() string {
	return c.DiskSize
}

func (c *Config) GetStorageClassName() string {
	return c.StorageClassName
}

func (c *Config) GetInstanceType() string {
	return c.InstanceType
}

func (c *Config) GetPreference() string {
	return c.Preference
}

func (c *Config) GetInstanceTypeKind() string {
	return c.InstanceTypeKind
}

func (c *Config) GetPreferenceKind() string {
	return c.PreferenceKind
}

func (c *Config) GetNetworks() interface{} {
	// Return networks as interface{} to avoid type conflicts
	return c.Networks
}

func (c *Config) GetCommunicator() string {
	return c.Communicator
}

func (c *Config) GetSSHUsername() string {
	return c.SSHUsername
}

func (c *Config) GetSSHPrivateKeyFile() string {
	return c.SSHPrivateKeyFile
}

func (c *Config) GetSSHPassword() string {
	return c.SSHPassword
}

func (c *Config) GetSSHRemotePort() int {
	return c.SSHRemotePort
}

func (c *Config) GetSSHLocalPort() int {
	return c.SSHLocalPort
}

func (c *Config) GetSSHHost() string {
	return c.SSHHost
}

func (c *Config) GetBootWait() time.Duration {
	// Default to 10 seconds if not specified
	if c.BootWait != "" {
		if duration, err := time.ParseDuration(c.BootWait); err == nil {
			return duration
		}
	}
	return 10 * time.Second
}

func (c *Config) GetSSHWaitTimeout() time.Duration {
	return c.SSHWaitTimeout
}

func (c *Config) GetInstallationWaitTimeout() time.Duration {
	return c.InstallationWaitTimeout
}

func (c *Config) GetKeepVM() bool {
	return c.KeepVM
}

func (c *Config) GetCloudImageVolumeName() string {
	return c.CloudImageVolumeName
}

func (c *Config) GetWinRMHost() string {
	return c.WinRMHost
}

func (c *Config) GetWinRMLocalPort() int {
	return c.WinRMLocalPort
}

func (c *Config) GetWinRMRemotePort() int {
	return c.WinRMRemotePort
}

func (c *Config) GetWinRMUsername() string {
	return c.WinRMUsername
}

func (c *Config) GetWinRMPassword() string {
	return c.WinRMPassword
}

func (c *Config) GetWinRMWaitTimeout() time.Duration {
	return c.WinRMWaitTimeout
}

func (c *Config) CommunicatorConfig() *communicator.Config {
	sshConfig := &communicator.Config{
		Type: "ssh",
	}

	if c.SSHHost != "" {
		sshConfig.SSHHost = c.SSHHost
	}
	if c.SSHLocalPort != 0 {
		sshConfig.SSHPort = c.SSHLocalPort
	}
	if c.SSHRemotePort != 0 {
		sshConfig.SSHPort = c.SSHRemotePort
	}
	if c.SSHUsername != "" {
		sshConfig.SSHUsername = c.SSHUsername
	}
	if c.SSHPassword != "" {
		sshConfig.SSHPassword = c.SSHPassword
	}
	if c.SSHPrivateKeyFile != "" {
		sshConfig.SSHPrivateKeyFile = c.SSHPrivateKeyFile
	}
	if c.SSHWaitTimeout != 0 {
		sshConfig.SSHWaitTimeout = c.SSHWaitTimeout
	}

	return sshConfig
}
