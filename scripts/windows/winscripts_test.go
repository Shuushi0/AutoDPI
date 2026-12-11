// Package winscripts holds checks of the Windows emergency brake script that can run
// on macOS/Linux: file encoding and line endings always, and with PowerShell 7
// available (AUTODPI_PWSH or pwsh on PATH) parsing plus a few behaviours run
// against stubs of the Windows-only commands. PowerShell 7 is not Windows
// PowerShell 5.1: what passes here still needs a run on Windows.
package winscripts

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func pwsh(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("AUTODPI_PWSH"); p != "" {
		return p
	}
	if p, err := exec.LookPath("pwsh"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	if p := filepath.Join(home, ".local/share/powershell-7.7.0/pwsh"); fileExists(p) {
		return p
	}
	t.Skip("no PowerShell 7 here (set AUTODPI_PWSH)")
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func runPS(t *testing.T, dir, script, stdin string, env ...string) string {
	t.Helper()
	f := filepath.Join(dir, "harness.ps1")
	if err := os.WriteFile(f, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pwsh(t), "-NoProfile", "-File", f)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = strings.NewReader(stdin)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func abs(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Windows PowerShell 5.1 reads a BOM-less script in the ANSI code page.
func TestEncoding(t *testing.T) {
	for _, f := range []string{"../restore-network.ps1"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		nonASCII := bytes.ContainsFunc(b, func(r rune) bool { return r > 0x7f })
		if nonASCII && !bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
			t.Errorf("%s has non-ASCII text but no UTF-8 BOM", f)
		}
	}
}

// No parse errors and nothing PowerShell 7 added to the grammar.
func TestScriptsParseWithoutPS7Syntax(t *testing.T) {
	dir := t.TempDir()
	out := runPS(t, dir, `
foreach ($f in $args) {}
foreach ($f in @('`+abs(t, "../restore-network.ps1")+`')) {
  $tok = $null; $err = $null
  $ast = [System.Management.Automation.Language.Parser]::ParseFile($f, [ref]$tok, [ref]$err)
  foreach ($e in $err) { "PARSE-ERROR $f $($e.Extent.StartLineNumber): $($e.Message)" }
  foreach ($k in $tok) { if ($k.Kind -in 'QuestionDot','QuestionLBracket','QuestionQuestion','QuestionQuestionEquals','AndAnd','OrOr') { "PS7-TOKEN $f $($k.Extent.StartLineNumber): $($k.Text)" } }
  if ($ast.FindAll({ $args[0] -is [System.Management.Automation.Language.TernaryExpressionAst] -or $args[0] -is [System.Management.Automation.Language.PipelineChainAst] }, $true).Count) { "PS7-SYNTAX $f" }
}
'done'`, "")
	if !strings.Contains(out, "done") || strings.Contains(out, "PARSE-ERROR") || strings.Contains(out, "PS7-") {
		t.Fatalf("parse check:\n%s", out)
	}
}

// The emergency brake may run inside a caller's try block. A command
// that cannot start (the installed autodpi.exe blocked by an antivirus or
// Smart App Control) is then a terminating error for the whole brake script:
// nothing after it runs. Run by itself it carries on.
func TestEmergencyBrakeSurvivesABlockedProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for whoami.exe is a shell script")
	}
	dir := t.TempDir()
	sys := filepath.Join(dir, "sr", "System32")
	pd := filepath.Join(dir, "pd", "AutoDPI")
	for _, d := range []string{sys, pd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(sys, "whoami.exe"), []byte("#!/bin/sh\necho 'Mandatory Label\\High Mandatory Level S-1-16-12288'\n"), 0o755)
	// Present but not runnable, the way a blocked program is.
	_ = os.WriteFile(filepath.Join(pd, "autodpi.exe"), []byte("\x7fELF-not-a-program"), 0o755)
	src, err := os.ReadFile("../restore-network.ps1")
	if err != nil {
		t.Fatal(err)
	}
	brake := strings.Replace(string(src), "[Environment]::GetFolderPath('CommonApplicationData')", "'"+filepath.Join(dir, "pd")+"'", 1)
	if err := os.WriteFile(filepath.Join(dir, "restore-network.ps1"), []byte(brake), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runPS(t, dir, `
$global:did = @()
function sc.exe { $global:did += "sc $args" }
function cmd.exe { $global:did += "cmd $args" }
function Stop-Service { $global:did += 'Stop-Service' }
function Get-Service { }
function Get-CimInstance { }
function Clear-DnsClientCache { $global:did += 'flush' }
function Find-NetRoute { }
# Run inside a try block, as a caller that catches errors does.
try { & (Join-Path $PWD 'restore-network.ps1') } catch { 'MENU-CATCH: ' + $_.Exception.Message }
'DID: ' + ($global:did -join ' | ')`, "", "SystemRoot="+filepath.Join(dir, "sr"))
	if !strings.Contains(out, "Stop-Service") || !strings.Contains(out, "flush") {
		t.Fatalf("the brake stopped before stopping anything:\n%s", out)
	}
}
