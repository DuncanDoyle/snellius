// Package comparekey holds the comparison keys and tokens that pkg/health emits
// and pkg/offline reads (bundle library design §8.1). The emitted values are stable.
package comparekey

import (
	"encoding/json"

	"github.com/DuncanDoyle/snellius/pkg/objects"
)

// The KGWUI-005 branch and its reason tokens.
const (
	BranchControllerNotReady = "not-ready"
	ReasonScaledToZero       = "scaled-to-zero"
	ReasonNotReady           = "not-ready"
)

// The KGWUI-021 branches and the controller branch's fixed reason token.
const (
	BranchRolloutController = "controller"
	BranchRolloutProxy      = "proxy"
	ReasonProgressDeadline  = "progress-deadline-exceeded"
)

// Key is the comparison key of one assessed subject: install, code, branch,
// subject and meaning key, written as a JSON array.
func Key(install, code, branch string, subject objects.Ref, meaning string) string {
	b, _ := json.Marshal(Parts{install, code, branch, subject.Group, subject.Kind, subject.Namespace, subject.Name, meaning}) // strings always marshal
	return string(b)
}

// Parts are a key's fields, in Key's order.
type Parts [8]string

// Parse returns k's fields; false when k is not a key Key wrote.
func Parse(k string) (Parts, bool) {
	var p []string
	if err := json.Unmarshal([]byte(k), &p); err != nil || len(p) != len(Parts{}) {
		return Parts{}, false
	}
	return Parts(p), true
}

// Install is the key's install ID.
func (p Parts) Install() string { return p[0] }

// Code is the key's finding code.
func (p Parts) Code() string { return p[1] }

// Branch is the key's branch token.
func (p Parts) Branch() string { return p[2] }

// Subject is the key's subject.
func (p Parts) Subject() objects.Ref {
	return objects.Ref{Group: p[3], Kind: p[4], Namespace: p[5], Name: p[6]}
}

// Meaning is the key's meaning key.
func (p Parts) Meaning() string { return p[7] }
