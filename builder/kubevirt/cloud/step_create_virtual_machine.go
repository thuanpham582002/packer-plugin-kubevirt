// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/utils/ptr"

	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/kubecli"
)

type StepCreateVirtualMachine struct {
	Config *Config
	Client kubecli.KubevirtClient
}

func (s *StepCreateVirtualMachine) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	name := s.Config.GetName()
	namespace := s.Config.GetNamespace()
	cloudImageVolumeName := s.Config.GetCloudImageVolumeName()

	ui.Sayf("Creating VM with cloud image (%s/%s)...", namespace, name)

	// Create the VirtualMachine
	virtualMachine := s.createCloudVirtualMachine(name, cloudImageVolumeName)

	_, err := s.Client.VirtualMachine(namespace).Create(ctx, virtualMachine, metav1.CreateOptions{})
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to create VirtualMachine: %v", err))
		return multistep.ActionHalt
	}

	ui.Sayf("Waiting for VM (%s/%s) to become ready...", namespace, name)

	// Wait for VM to be ready
	if err := s.waitUntilVirtualMachineReady(ctx); err != nil {
		ui.Error(fmt.Sprintf("VM failed to become ready: %v", err))
		return multistep.ActionHalt
	}

	ui.Say("VM is ready")

	// Store VM name for cleanup
	state.Put("vm_name", name)

	return multistep.ActionContinue
}

func (s *StepCreateVirtualMachine) Cleanup(state multistep.StateBag) {
	if s.Config.GetKeepVM() {
		ui := state.Get("ui").(packer.Ui)
		ui.Say("KeepVM is true, keeping VM for debugging")
		return
	}

	ui := state.Get("ui").(packer.Ui)
	vmName, ok := state.Get("vm_name").(string)
	if !ok {
		return
	}

	namespace := s.Config.GetNamespace()
	ui.Sayf("Cleaning up VM (%s/%s)...", namespace, vmName)

	// Delete the VM immediately (follows ISO builder pattern)
	_ = s.Client.VirtualMachine(namespace).Delete(context.Background(), vmName, metav1.DeleteOptions{
		GracePeriodSeconds: ptr.To(int64(0)),
	})
}

func (s *StepCreateVirtualMachine) createCloudVirtualMachine(name, cloudImageVolumeName string) *v1.VirtualMachine {
	// namespace will be used where needed in the function

	// Set default values from config or use defaults
	instanceTypeKind := s.Config.GetInstanceTypeKind()
	if instanceTypeKind == "" {
		instanceTypeKind = "virtualmachineclusterinstancetype"
	}
	preferenceKind := s.Config.GetPreferenceKind()
	if preferenceKind == "" {
		preferenceKind = "virtualmachineclusterpreference"
	}
	diskSize := s.Config.GetDiskSize()
	if diskSize == "" {
		diskSize = "20Gi"
	}
	storageClassName := s.Config.GetStorageClassName()
	if storageClassName == "" {
		storageClassName = "csi-rbd-sc"
	}
	instanceType := s.Config.GetInstanceType()
	if instanceType == "" {
		instanceType = "u1.medium"
	}
	preference := s.Config.GetPreference()
	if preference == "" {
		preference = "ubuntu"
	}

	// Convert networks
	networks := s.getNetworksFromConfig()
	vmNetworks := make([]v1.Network, len(networks))
	vmInterfaces := make([]v1.Interface, len(networks))

	for i, n := range networks {
		vmNetworks[i], vmInterfaces[i] = convertToNetwork(n)
	}

	// Create volumes - cloud image as root disk
	volumes := []v1.Volume{
		{
			Name: "rootdisk",
			VolumeSource: v1.VolumeSource{
				DataVolume: &v1.DataVolumeSource{
					Name: cloudImageVolumeName,
				},
			},
		},
	}

	// Add cloud-init volume
	cloudInitVolume := v1.Volume{
		Name: "cloudinitdisk",
		VolumeSource: v1.VolumeSource{
			CloudInitNoCloud: &v1.CloudInitNoCloudSource{
				UserDataSecretRef: &corev1.LocalObjectReference{
					Name: name + "-cloudinit",
				},
			},
		},
	}
	volumes = append(volumes, cloudInitVolume)

	// Create disks - cloud image as boot disk with highest priority
	disks := []v1.Disk{
		{
			Name:      "rootdisk",
			BootOrder: ptr.To(uint(1)), // Boot from cloud image first
			DiskDevice: v1.DiskDevice{
				Disk: &v1.DiskTarget{
					Bus: "virtio",
				},
			},
		},
	}

	// Add cloud-init disk
	cloudInitDisk := v1.Disk{
		Name: "cloudinitdisk",
		DiskDevice: v1.DiskDevice{
			Disk: &v1.DiskTarget{
				Bus: "virtio",
			},
		},
	}
	disks = append(disks, cloudInitDisk)

	// Create VM spec
	virtualMachine := &v1.VirtualMachine{
		TypeMeta: metav1.TypeMeta{
			APIVersion: v1.GroupVersion.String(),
			Kind:       "VirtualMachine",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"app.kubernetes.io/name":      "packer-builder",
				"app.kubernetes.io/component": "cloud-builder",
			},
		},
		Spec: v1.VirtualMachineSpec{
			RunStrategy: ptr.To(v1.RunStrategyAlways),
			Instancetype: &v1.InstancetypeMatcher{
				Kind: instanceTypeKind,
				Name: instanceType,
			},
			Preference: &v1.PreferenceMatcher{
				Kind: preferenceKind,
				Name: preference,
			},
			Template: &v1.VirtualMachineInstanceTemplateSpec{
				Spec: v1.VirtualMachineInstanceSpec{
					Domain: v1.DomainSpec{
						Devices: v1.Devices{
							Interfaces: vmInterfaces,
							Disks:      disks,
						},
					},
					Networks: vmNetworks,
					Volumes:  volumes,
				},
			},
		},
	}

	return virtualMachine
}

func (s *StepCreateVirtualMachine) waitUntilVirtualMachineReady(ctx context.Context) error {
	name := s.Config.GetName()
	namespace := s.Config.GetNamespace()

	return wait.PollUntilContextTimeout(ctx, 2*time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		vm, err := s.Client.VirtualMachine(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}

		return vm.Status.Ready, nil
	})
}

func convertToNetwork(n Network) (v1.Network, v1.Interface) {
	vmNetwork := v1.Network{
		Name: n.Name,
	}

	vmInterface := v1.Interface{
		Name: n.Name,
	}

	if n.NetworkSource.Pod != nil {
		vmNetwork.Pod = &v1.PodNetwork{}
		vmInterface.InterfaceBindingMethod = v1.InterfaceBindingMethod{
			Masquerade: &v1.InterfaceMasquerade{},
		}

		// Configure CIDRs if specified
		if n.NetworkSource.Pod.VMNetworkCIDR != "" {
			vmNetwork.Pod.VMNetworkCIDR = n.NetworkSource.Pod.VMNetworkCIDR
		}
		if n.NetworkSource.Pod.VMIPv6NetworkCIDR != "" {
			vmNetwork.Pod.VMIPv6NetworkCIDR = n.NetworkSource.Pod.VMIPv6NetworkCIDR
		}
	}

	if n.NetworkSource.Multus != nil {
		vmNetwork.Multus = &v1.MultusNetwork{
			NetworkName: n.NetworkSource.Multus.NetworkName,
		}
		if n.NetworkSource.Multus.Default {
			vmInterface.InterfaceBindingMethod = v1.InterfaceBindingMethod{
				Bridge: &v1.InterfaceBridge{},
			}
		}
	}

	return vmNetwork, vmInterface
}

// getNetworksFromConfig returns a simple default network configuration
func (s *StepCreateVirtualMachine) getNetworksFromConfig() []Network {
	// For now, return a default pod network
	return []Network{
		{
			Name: "default",
			NetworkSource: NetworkSource{
				Pod: &PodNetwork{
					VMNetworkCIDR: "10.0.2.0/24",
				},
			},
		},
	}
}
