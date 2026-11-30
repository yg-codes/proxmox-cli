package main

// Typed-confirmation input tests.
//
// confirmExactText used to read its answer with fmt.Scanln into one string,
// which stops at the first space: typing "DELETE ALL" stored "DELETE" and the
// command cancelled. These tests pin the whole-line contract through the real
// command tree (snapshot delete --all against the harness fixture) and at the
// prompt helper itself.

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yg-codes/proxmox-cli/pkg/config"
)

// feedStdin replaces os.Stdin with a pipe holding input for the rest of the
// test, the way `printf 'DELETE ALL\n' | pve …` feeds the command.
func feedStdin(t *testing.T, input string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	if _, err := io.WriteString(w, input); err != nil {
		t.Fatalf("write stdin pipe: %v", err)
	}
	_ = w.Close()
	orig := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
}

// The reported defect: `vm snapshot delete --all` on one VM asks for
// "DELETE ALL". Typed exactly, it must delete the snapshots. Before the fix
// the prompt read only "DELETE" and printed "Operation cancelled".
func TestHandlerSnapshotDeleteAllTypedConfirmationAccepted(t *testing.T) {
	f := newAPIFixture(t)
	f.addVM("100", "vm-100", "running", "snap-a", "snap-b")

	feedStdin(t, "DELETE ALL\n")
	out, err := execCLI(t, f, "vm", "snapshot", "delete", "--vmid", "100", "--all")

	if err != nil {
		t.Fatalf("snapshot delete --all after typing DELETE ALL: err=%v, want nil", err)
	}
	if !strings.Contains(out, "Type 'DELETE ALL' to confirm: ") {
		t.Error("typed confirmation prompt was not shown; test did not exercise the interactive path")
	}
	if strings.Contains(out, "Operation cancelled") {
		t.Error("typed confirmation was rejected: output says 'Operation cancelled'")
	}
	if got := f.snaps("100"); len(got) != 0 {
		t.Errorf("VM 100 snaps=%v, want all deleted", got)
	}
}

// Control: anything but the exact phrase still aborts before any deletion.
func TestHandlerSnapshotDeleteAllTypedConfirmationRejected(t *testing.T) {
	f := newAPIFixture(t)
	f.addVM("100", "vm-100", "running", "snap-a", "snap-b")

	feedStdin(t, "DELETE\n")
	out, err := execCLI(t, f, "vm", "snapshot", "delete", "--vmid", "100", "--all")

	if err != nil {
		t.Fatalf("rejected confirmation: err=%v, want nil (cancel exits 0)", err)
	}
	if !strings.Contains(out, "Type 'DELETE ALL' to confirm: ") {
		t.Error("typed confirmation prompt was not shown; test did not exercise the interactive path")
	}
	if !strings.Contains(out, "Operation cancelled") {
		t.Error("partial phrase was accepted")
	}
	if got := f.snaps("100"); len(got) != 2 {
		t.Errorf("VM 100 snaps=%v, want both kept", got)
	}
}

func TestConfirmExactText(t *testing.T) {
	tests := []struct {
		name     string
		typed    string
		required string
		want     bool
	}{
		{"multi-word phrase", "DELETE ALL\n", "DELETE ALL", true},
		{"second multi-word phrase", "FORCE STOP\n", "FORCE STOP", true},
		{"single word", "RESTORE\n", "RESTORE", true},
		{"count", "5\n", "5", true},
		{"surrounding whitespace and CRLF", "  DELETE ALL  \r\n", "DELETE ALL", true},
		{"no newline before EOF", "DELETE ALL", "DELETE ALL", true},
		{"partial phrase", "DELETE\n", "DELETE ALL", false},
		{"trailing words", "DELETE ALL now\n", "DELETE ALL", false},
		{"wrong case", "delete all\n", "DELETE ALL", false},
		{"empty line", "\n", "DELETE ALL", false},
		{"EOF without input", "", "DELETE ALL", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			savedBatch, savedCfg := batchMode, cfg
			t.Cleanup(func() { batchMode, cfg = savedBatch, savedCfg })
			batchMode, cfg = false, &config.Config{}

			feedStdin(t, tt.typed)
			if got := confirmExactText("Type '"+tt.required+"' to confirm: ", tt.required); got != tt.want {
				t.Errorf("confirmExactText(typed %q, required %q) = %v, want %v",
					tt.typed, tt.required, got, tt.want)
			}
		})
	}
}

// Reading the typed phrase must not take the next prompt's answer with it.
// Other prompts in this process (the VM selector, the protection menu) still
// read stdin with fmt.Scanln, so a buffered reader in confirmExactText would
// swallow their input whenever stdin carries several lines at once.
func TestConfirmExactTextLeavesNextPromptInput(t *testing.T) {
	savedBatch, savedCfg := batchMode, cfg
	t.Cleanup(func() { batchMode, cfg = savedBatch, savedCfg })
	batchMode, cfg = false, &config.Config{}

	feedStdin(t, "DELETE ALL\n1\n")
	if !confirmExactText("Type 'DELETE ALL' to confirm: ", "DELETE ALL") {
		t.Fatal("confirmExactText rejected the exact phrase")
	}

	var next string
	if _, err := fmt.Fscanln(os.Stdin, &next); err != nil || next != "1" {
		t.Fatalf("next prompt read %q, err=%v; want \"1\", err=nil (input was lost)", next, err)
	}
}
