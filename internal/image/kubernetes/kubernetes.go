/*
Copyright © 2025-2026 SUSE LLC
SPDX-License-Identifier: Apache-2.0

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package kubernetes

import (
	"fmt"

	"github.com/suse/elemental/v3/internal/image/auth"
	"github.com/suse/elemental/v3/pkg/helm"
)

const (
	NodeTypeServer = "server"
	NodeTypeAgent  = "agent"
)

const (
	NodePasswordStable = "stable"
	NodePasswordRKE2   = "rke2"
)

type Kubernetes struct {
	// RemoteManifests - manifest URLs specified under config/kubernetes/cluster.yaml
	RemoteManifests []string `yaml:"manifests,omitempty" validate:"dive,required,url"`
	// Helm - charts specified under config/kubernetes/cluster.yaml
	Helm *Helm `yaml:"helm,omitempty" validate:"omitempty"`
	// LocalManifests - local manifest files specified under config/kubernetes/manifests
	LocalManifests []string
	Nodes          Nodes   `yaml:"nodes,omitempty" validate:"dive"`
	Network        Network `yaml:"network,omitempty"`
	Config         Config  `yaml:"-"`

	EmbeddedRegistry *EmbeddedRegistry `yaml:"embeddedRegistry,omitempty" validate:"omitempty"`

	// NodePassword defines how the RKE2 node password is handled. 'stable' derives the node password
	// from the cluster token and the machine SMBIOS UUID, so a node re-registering with the same
	// hostname is accepted after losing its state (e.g. RAM disk based nodes after a reboot).
	// 'rke2' keeps the RKE2 default of a randomly generated password.
	NodePassword string `yaml:"nodePassword,omitempty" validate:"omitempty,oneof=stable rke2"`
}

type EmbeddedRegistry struct {
	ContainerImages []ContainerImage `yaml:"containerImages,omitempty" validate:"dive"`
	Registries      []Registry       `yaml:"registries,omitempty" validate:"dive"`
}

type ContainerImage struct {
	Name string `yaml:"name" validate:"required"`
}

type Registry struct {
	URI         string            `yaml:"uri" validate:"required"`
	Credentials *auth.Credentials `yaml:"credentials,omitempty"`
}

type Config struct {
	// AgentFilePath path to agent.yaml rke2 configuration file
	AgentFilePath string
	// ServerFilePath path to server.yaml rke2 configuration file
	ServerFilePath string
	// RegistriesFilePath path to the registries.yaml rke2 configuration file
	RegistriesFilePath string
}

type Helm struct {
	Charts       []*HelmChart      `yaml:"charts" validate:"dive"`
	Repositories []*HelmRepository `yaml:"repositories" validate:"dive"`
}

func (h *Helm) ChartRepositories() map[string]string {
	m := map[string]string{}
	for _, repo := range h.Repositories {
		m[repo.Name] = repo.URL
	}

	return m
}

// ValueFiles maps the release name of each chart to its values file
func (h *Helm) ValueFiles() map[string]string {
	m := map[string]string{}
	for _, chart := range h.Charts {
		m[chart.GetReleaseName()] = chart.ValuesFile
	}

	return m
}

type HelmChart struct {
	Name            string   `yaml:"name" validate:"required,helmreleasename"`
	RepositoryName  string   `yaml:"repositoryName" validate:"required"`
	Version         string   `yaml:"version" validate:"required"`
	TargetNamespace string   `yaml:"targetNamespace" validate:"required"`
	ValuesFile      string   `yaml:"valuesFile"`
	APIVersions     []string `yaml:"apiVersions,omitempty"`
	ReleaseName     string   `yaml:"releaseName,omitempty" validate:"omitempty,helmreleasename"`
}

func (c *HelmChart) GetName() string {
	return c.Name
}

// GetReleaseName returns the Helm release name of the chart, which defaults to the chart name
func (c *HelmChart) GetReleaseName() string {
	if c.ReleaseName != "" {
		return c.ReleaseName
	}

	return c.Name
}

func (c *HelmChart) GetAPIVersions() []string {
	return c.APIVersions
}

func (c *HelmChart) GetVersion() string {
	return c.Version
}

func (c *HelmChart) GetInlineValues() map[string]any {
	return nil
}

func (c *HelmChart) GetRepositoryName() string {
	return c.RepositoryName
}

func (c *HelmChart) ToCRD(values []byte, repository string, hasAuth, skipTLSVerify bool) (*helm.CRD, error) {
	return helm.NewCRD(c.GetReleaseName(), c.TargetNamespace, c.Name, c.Version, string(values), repository, hasAuth, skipTLSVerify)
}

type HelmRepository struct {
	Name                  string            `yaml:"name" validate:"required"`
	URL                   string            `yaml:"url" validate:"required,url"`
	Credentials           *auth.Credentials `yaml:"credentials,omitempty"`
	InsecureSkipTLSVerify bool              `yaml:"insecureSkipTLSVerify,omitempty"`
}

type Node struct {
	Hostname string `yaml:"hostname" validate:"required,hostname"`
	Type     string `yaml:"type" validate:"required,oneof=server agent"`
	Init     bool   `yaml:"init,omitempty"`
}

type Nodes []Node

// FindInitNode loops through all available node definitions and returns the first one with
// 'init: true', or if none is found, picks the first server Node. Returns an error if list consists only
// of agent nodes. Returns nil if node list is empty.
func FindInitNode(nodes Nodes) (*Node, error) {
	var pick *Node
	if len(nodes) == 0 {
		return nil, nil
	}

	for _, n := range nodes {
		if n.Init {
			return &n, nil
		}

		if pick == nil && n.Type == NodeTypeServer {
			pick = &n
		}
	}

	if pick == nil {
		return nil, fmt.Errorf("could not find suitable init node from node list: %+v", nodes)
	}

	return pick, nil
}

type Network struct {
	APIHost    string `yaml:"apiHost"`
	APIVIP4    string `yaml:"apiVIP,omitempty" validate:"omitempty"`
	APIVIP6    string `yaml:"apiVIP6,omitempty" validate:"omitempty,ipv6"`
	APIVIPMode string `yaml:"apiVIPMode,omitempty" validate:"omitempty,oneof=managed external"`
}

func (n Network) IsManagedInternally() bool {
	return (n.APIVIP4 != "" || n.APIVIP6 != "") && (n.APIVIPMode == "managed" || n.APIVIPMode == "")
}
