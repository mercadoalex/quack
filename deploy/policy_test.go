// Package deploy_test guards the privilege policy of the default manifests.
// The opt-in privileged profile lives in deploy/privileged and is not checked here.
package deploy_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"sigs.k8s.io/yaml"
)

var defaultManifests = []string{
	"../manifests/quack-service.yaml",
	"../manifests/scheduler-daemonset.yaml",
	"../k8s/scx-mus-daemonset.yaml",
}

// Capabilities a default container may add. Anything else needs a deliberate change here.
var allowedCaps = map[string]bool{"BPF": true, "PERFMON": true, "SYS_RESOURCE": true}

type container struct {
	Name            string `json:"name"`
	SecurityContext struct {
		Privileged               *bool `json:"privileged"`
		AllowPrivilegeEscalation *bool `json:"allowPrivilegeEscalation"`
		Capabilities             struct {
			Add  []string `json:"add"`
			Drop []string `json:"drop"`
		} `json:"capabilities"`
	} `json:"securityContext"`
}

type doc struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		Template struct {
			Spec struct {
				HostPID         bool        `json:"hostPID"`
				HostNetwork     bool        `json:"hostNetwork"`
				Containers      []container `json:"containers"`
				SecurityContext struct {
					SeccompProfile *struct {
						Type string `json:"type"`
					} `json:"seccompProfile"`
				} `json:"securityContext"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
}

func TestDefaultManifestsAreLeastPrivilege(t *testing.T) {
	daemonSets := 0
	for _, path := range defaultManifests {
		raw, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range bytes.Split(raw, []byte("\n---")) {
			var d doc
			if err := yaml.Unmarshal(part, &d); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			if d.Kind != "DaemonSet" {
				continue
			}
			daemonSets++
			name := path + " " + d.Metadata.Name
			spec := d.Spec.Template.Spec
			if spec.HostPID {
				t.Errorf("%s: hostPID must not be set", name)
			}
			if spec.HostNetwork {
				t.Errorf("%s: hostNetwork must not be set", name)
			}
			if spec.SecurityContext.SeccompProfile == nil || spec.SecurityContext.SeccompProfile.Type != "RuntimeDefault" {
				t.Errorf("%s: pod seccompProfile must be RuntimeDefault", name)
			}
			if len(spec.Containers) == 0 {
				t.Errorf("%s: no containers", name)
			}
			for _, c := range spec.Containers {
				sc := c.SecurityContext
				cn := name + "/" + c.Name
				if sc.Privileged != nil && *sc.Privileged {
					t.Errorf("%s: privileged must not be true", cn)
				}
				if sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
					t.Errorf("%s: allowPrivilegeEscalation must be false", cn)
				}
				if len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" {
					t.Errorf("%s: capabilities.drop must be [ALL]", cn)
				}
				for _, c := range sc.Capabilities.Add {
					if !allowedCaps[c] {
						t.Errorf("%s: capability %s is not in the allowed list", cn, c)
					}
				}
			}
		}
	}
	if daemonSets != 3 {
		t.Errorf("expected 3 DaemonSets in the default manifests, found %d", daemonSets)
	}
}
