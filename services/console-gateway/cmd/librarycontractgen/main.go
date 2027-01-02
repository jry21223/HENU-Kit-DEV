package main

import (
	"crypto/sha256"
	"fmt"
	"go/format"
	"os"

	"gopkg.in/yaml.v3"
)

type document struct {
	Paths map[string]map[string]struct {
		OperationID string `yaml:"operationId"`
	} `yaml:"paths"`
}

func main() {
	source, err := os.ReadFile("../../packages/api-contracts/openapi/library.yaml")
	fail(err)
	var spec document
	fail(yaml.Unmarshal(source, &spec))
	routes := map[string]string{}
	for path, methods := range spec.Paths {
		for _, operation := range methods {
			routes[operation.OperationID] = path
		}
	}
	for _, id := range []string{"getLibraryConsoleReadiness", "getLibraryWorkspace", "executeLibraryCommand", "getLibraryOperation", "getConsoleMaterials", "getConsoleMaterialAccessStatus", "getConsoleLibraryAudit", "dryRunConsoleReleaseChangeRequest", "confirmConsoleReleaseChangeRequest", "getConsoleReleaseChangeRequest"} {
		if routes[id] == "" {
			fail(fmt.Errorf("required Library operation %s is missing", id))
		}
	}
	digest := sha256.Sum256(source)
	generated := fmt.Sprintf(`// Code generated from library.yaml (SHA256 %x); DO NOT EDIT.
package library

const (
	ReadinessPath = %q
	WorkspacePath = %q
	CommandPath = %q
	OperationPath = %q
ConsoleMaterialsPath = %q
ConsoleMaterialAccessStatusPath = %q
ConsoleAuditPath = %q
ReleaseChangeDryRunPath = %q
ReleaseChangeConfirmPath = %q
ReleaseChangeStatusPath = %q
)
`, digest, routes["getLibraryConsoleReadiness"], routes["getLibraryWorkspace"], routes["executeLibraryCommand"], routes["getLibraryOperation"], routes["getConsoleMaterials"], routes["getConsoleMaterialAccessStatus"], routes["getConsoleLibraryAudit"], routes["dryRunConsoleReleaseChangeRequest"], routes["confirmConsoleReleaseChangeRequest"], routes["getConsoleReleaseChangeRequest"])
	formatted, err := format.Source([]byte(generated))
	fail(err)
	fail(os.MkdirAll("internal/library", 0o755))
	fail(os.WriteFile("internal/library/contract_generated.go", formatted, 0o644))
}
func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
