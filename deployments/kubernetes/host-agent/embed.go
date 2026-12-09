// Package hostagent embeds the Kubernetes RBAC manifests of the single host
// agent so `observe-agent kubernetes rbac` (used by install-agent.sh) always
// prints the manifests matching the installed agent version.
package hostagent

import _ "embed"

// RBAC is the read-only access (rbac.yaml).
//
//go:embed rbac.yaml
var RBAC string

// Operate is the opt-in write access (rbac-operate.yaml).
//
//go:embed rbac-operate.yaml
var Operate string
