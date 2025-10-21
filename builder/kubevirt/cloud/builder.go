// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/hcl/v2/hcldec"
	"github.com/hashicorp/packer-plugin-sdk/communicator"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/multistep/commonsteps"
	"github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/hashicorp/packer-plugin-sdk/template/interpolate"
	"golang.org/x/crypto/ssh"

	"k8s.io/client-go/kubernetes"

	"kubevirt.io/client-go/kubecli"
)

type Builder struct {
	config    Config
	runner    multistep.Runner
	client    kubecli.KubevirtClient
	clientset *kubernetes.Clientset
}

func (b *Builder) ConfigSpec() hcldec.ObjectSpec {
	return b.config.FlatMapstructure().HCL2Spec()
}

func (b *Builder) Prepare(raws ...interface{}) ([]string, []string, error) {
	warnings, errs := b.config.Prepare(raws...)
	if errs != nil {
		return nil, warnings, errs
	}

	kubeConfig := b.config.KubeConfig
	if kubeConfig == "" {
		kubeConfig = os.Getenv("KUBECONFIG")
	}
	if kubeConfig == "" {
		return nil, warnings, fmt.Errorf("KUBECONFIG environment variable is not set and kube_config is not provided")
	}

	client, err := kubecli.GetKubevirtClientFromFlags("", kubeConfig)
	if err != nil {
		return nil, warnings, fmt.Errorf("failed to get kubevirt client: %w", err)
	}
	b.client = client

	clientset, err := kubernetes.NewForConfig(client.Config())
	if err != nil {
		return nil, warnings, fmt.Errorf("failed to get kubernetes clientset: %w", err)
	}
	b.clientset = clientset

	return nil, warnings, nil
}

func (b *Builder) Run(ctx context.Context, ui packer.Ui, hook packer.Hook) (packer.Artifact, error) {
	steps := []multistep.Step{}
	steps = append(steps,
		&StepValidateCloudImage{
			Config: &b.config,
			Client: b.client,
		},
		&StepCreateCloudInit{
			Config: &b.config,
			Client: b.clientset,
		},
		&StepCreateVirtualMachine{
			Config: &b.config,
			Client: b.client,
		},
		&StepWaitForInstallation{
			Config: &b.config,
		},
	)

	// Add communicator setup steps
	if b.config.Communicator == "ssh" {
		sshSteps, errs := b.buildSSHSteps()
		if len(errs) > 0 {
			ui.Errorf("SSH communicator config error: %v", errs[0])
			return nil, errs[0]
		}
		steps = append(steps, sshSteps...)
	}

	if b.config.Communicator == "winrm" {
		winRMSteps, errs := b.buildWinRMSteps()
		if len(errs) > 0 {
			ui.Errorf("WinRM communicator config error: %v", errs[0])
			return nil, errs[0]
		}
		steps = append(steps, winRMSteps...)
	}

	// Add cleanup and golden image creation steps
	steps = append(steps,
		&StepStopVirtualMachine{
			Config: &b.config,
			Client: b.client,
		},
		&StepCreateGoldenImage{
			Config: &b.config,
			Client: b.client,
		},
	)

	state := new(multistep.BasicStateBag)
	state.Put("hook", hook)
	state.Put("ui", ui)

	b.runner = commonsteps.NewRunner(steps, b.config.PackerConfig, ui)
	b.runner.Run(ctx, state)

	if rawErr, ok := state.GetOk("error"); ok {
		return nil, rawErr.(error)
	}

	if _, ok := state.GetOk(multistep.StateCancelled); ok {
		return nil, fmt.Errorf("build was cancelled")
	}

	if _, ok := state.GetOk(multistep.StateHalted); ok {
		return nil, fmt.Errorf("build was halted")
	}

	artifact := &Artifact{
		builderId:       "kubevirt.cloud",
		goldenImageName: state.Get("golden_image_name").(string),
		namespace:       state.Get("golden_image_namespace").(string),
		builder:         b,
	}

	return artifact, nil
}

func (b *Builder) buildSSHSteps() ([]multistep.Step, []error) {
	commConfig := &communicator.Config{
		Type: b.config.Communicator,
		SSH: communicator.SSH{
			SSHHost:     b.config.SSHHost,
			SSHPort:     b.config.SSHLocalPort,
			SSHUsername: b.config.SSHUsername,
			SSHPassword: b.config.SSHPassword,
			SSHTimeout:  b.config.SSHWaitTimeout,
		},
	}

	if errs := commConfig.Prepare(&interpolate.Context{}); len(errs) > 0 {
		return nil, errs
	}

	stepList := []multistep.Step{
		&StepStartPortForward{
			Config:        &b.config,
			Client:        b.client,
			ForwarderFunc: DefaultPortForwarder,
		},
		&communicator.StepConnect{
			Config: commConfig,
			Host: func(state multistep.StateBag) (string, error) {
				return commConfig.SSH.SSHHost, nil
			},
			SSHConfig: func(state multistep.StateBag) (*ssh.ClientConfig, error) {
				return &ssh.ClientConfig{
					User: b.config.SSHUsername,
					Auth: []ssh.AuthMethod{
						ssh.Password(b.config.SSHPassword),
					},
					HostKeyCallback: ssh.InsecureIgnoreHostKey(),
				}, nil
			},
			SSHPort: func(state multistep.StateBag) (int, error) {
				return b.config.SSHLocalPort, nil
			},
		},
		&commonsteps.StepProvision{},
	}

	return stepList, nil
}

func (b *Builder) buildWinRMSteps() ([]multistep.Step, []error) {
	commConfig := &communicator.Config{
		Type: b.config.Communicator,
		WinRM: communicator.WinRM{
			WinRMHost:     b.config.WinRMHost,
			WinRMPort:     b.config.WinRMLocalPort,
			WinRMUser:     b.config.WinRMUsername,
			WinRMPassword: b.config.WinRMPassword,
			WinRMTimeout:  b.config.WinRMWaitTimeout,
		},
	}

	if errs := commConfig.Prepare(&interpolate.Context{}); len(errs) > 0 {
		return nil, errs
	}

	stepList := []multistep.Step{
		&StepStartPortForward{
			Config:        &b.config,
			Client:        b.client,
			ForwarderFunc: DefaultPortForwarder,
		},
		&communicator.StepConnect{
			Config: commConfig,
			Host: func(state multistep.StateBag) (string, error) {
				return commConfig.WinRMHost, nil
			},
			WinRMConfig: func(state multistep.StateBag) (*communicator.WinRMConfig, error) {
				return &communicator.WinRMConfig{
					Username: b.config.WinRMUsername,
					Password: b.config.WinRMPassword,
				}, nil
			},
			WinRMPort: func(state multistep.StateBag) (int, error) {
				return b.config.WinRMLocalPort, nil
			},
		},
		&commonsteps.StepProvision{},
	}

	return stepList, nil
}

// Artifact implements packer.Artifact
type Artifact struct {
	builderId       string
	goldenImageName string
	namespace       string
	builder         *Builder
}

func (a *Artifact) BuilderId() string {
	return a.builderId
}

func (a *Artifact) Files() []string {
	return []string{}
}

func (a *Artifact) Id() string {
	return fmt.Sprintf("%s:%s", a.namespace, a.goldenImageName)
}

func (a *Artifact) String() string {
	return fmt.Sprintf("Golden Image: %s/%s", a.namespace, a.goldenImageName)
}

func (a *Artifact) State(name string) interface{} {
	switch name {
	case "golden_image_name":
		return a.goldenImageName
	case "namespace":
		return a.namespace
	default:
		return nil
	}
}

func (a *Artifact) Destroy() error {
	// Golden images are meant to be preserved
	return nil
}
