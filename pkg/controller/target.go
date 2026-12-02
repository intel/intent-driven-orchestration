package controller

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// resolveTarget confines a workload reference to the namespace of its Intent.
// Accept the legacy namespace/name spelling only when the namespace matches.
func resolveTarget(namespace, reference string) (string, error) {
	parts := strings.Split(reference, "/")
	name := reference
	if len(parts) == 2 && parts[0] == namespace {
		name = parts[1]
	} else if len(parts) != 1 {
		return "", fmt.Errorf("target must be in the Intent namespace")
	}
	if len(validation.IsDNS1123Label(namespace)) != 0 || len(validation.IsDNS1123Subdomain(name)) != 0 {
		return "", fmt.Errorf("invalid target namespace or name")
	}
	return namespace + "/" + name, nil
}
