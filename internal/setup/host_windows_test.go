// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"
)

// taskText is a task definition in scripts/dev-task.ps1's shape as `schtasks /Query /XML` prints
// it, every path and the SID a placeholder; %ROOT% is replaced with the root the action names.
const taskText = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Broodforge instance dev-live, always up: serve --discord live on C:\Broodforge\dev-live, started at boot by scripts\dev-task.ps1 run.</Description>
    <URI>\Broodforge-dev-live</URI>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>S-1-5-21-1111111111-2222222222-3333333333-1001</UserId>
      <LogonType>S4U</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>C:\WINDOWS\System32\WindowsPowerShell\v1.0\powershell.exe</Command>
      <Arguments>-NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden -File "C:\src\broodforge\scripts\dev-task.ps1" run -Instance dev-live -Root "%ROOT%" -Discord live</Arguments>
      <WorkingDirectory>C:\src\broodforge</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`

// asPipe is text as schtasks gives it through a pipe (seen on the PC, 2026-11-27): single-byte,
// no byte order mark, CR CR LF line ends, encoding="UTF-16" still declared.
func asPipe(text string) []byte { return []byte(strings.ReplaceAll(text, "\n", "\r\r\n")) }

// asUTF16 is text as UTF-16LE with a byte order mark and CR LF line ends, as a file would hold it.
func asUTF16(text string) []byte {
	u := utf16.Encode([]rune(strings.ReplaceAll(text, "\n", "\r\n")))
	b := []byte{0xFF, 0xFE}
	for _, c := range u {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

// TestTaskXMLFromPipe: the text as a pipe gives it and the same text as UTF-16LE with a byte
// order mark both yield the principal and the action, and the root in the action's arguments.
func TestTaskXMLFromPipe(t *testing.T) {
	const root = `C:\Broodforge\dev-live`
	text := strings.ReplaceAll(taskText, "%ROOT%", root)
	for _, c := range []struct {
		name string
		b    []byte
	}{{"pipe", asPipe(text)}, {"utf-16le", asUTF16(text)}} {
		t.Run(c.name, func(t *testing.T) {
			d, err := parseTaskXML(c.b)
			if err != nil {
				t.Fatal(err)
			}
			want := taskDef{UserID: "S-1-5-21-1111111111-2222222222-3333333333-1001", LogonType: "S4U",
				Command:   `C:\WINDOWS\System32\WindowsPowerShell\v1.0\powershell.exe`,
				Arguments: `-NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden -File "C:\src\broodforge\scripts\dev-task.ps1" run -Instance dev-live -Root "` + root + `" -Discord live`}
			if d != want {
				t.Errorf("got  %+v\nwant %+v", d, want)
			}
			if r := taskRoot(d.Arguments); r != root {
				t.Errorf("root %q", r)
			}
		})
	}
	if _, err := parseTaskXML([]byte("ERROR: The system cannot find the file specified.\r\n")); err == nil {
		t.Error("schtasks' refusal parsed as a task")
	}
}

// TestStartTaskRoot: the root as each form writes it, quoted or bare, compared with this root as
// cleaned paths, letter case ignored.
func TestStartTaskRoot(t *testing.T) {
	for _, c := range []struct{ args, root string }{
		{`run -Instance dev-live -Root "C:\Broodforge\dev live" -Discord live`, `C:\Broodforge\dev live`},
		{`run -root "C:\x"`, `C:\x`},
		{`--root "C:\Broodforge\main" serve --restart`, `C:\Broodforge\main`},
		{`--root C:/Broodforge/main serve`, `C:/Broodforge/main`},
		{`-File x.ps1 run -Instance dev-live`, ``},
		{`--rooted C:\x serve`, ``},
	} {
		if r := taskRoot(c.args); r != c.root {
			t.Errorf("taskRoot(%q) = %q, want %q", c.args, r, c.root)
		}
	}
	if !sameRoot(`C:\Broodforge\Dev-Live\`, `c:/broodforge/dev-live`) || sameRoot(`C:\Broodforge\dev`, `C:/Broodforge/dev-live`) || sameRoot("", "") {
		t.Error("sameRoot")
	}
}

// TestStartServiceInstalled: Broodforge-<instance> first, then Broodforge; a task naming another
// root, one this account cannot read (schtasks refuses) and one whose text does not parse are
// none.
func TestStartServiceInstalled(t *testing.T) {
	const root = "C:/Broodforge/dev-live"
	tasks := map[string][]byte{}
	query := func(name string) ([]byte, error) {
		if b, ok := tasks[name]; ok {
			return b, nil
		}
		return nil, errors.New("exit status 1")
	}
	if name, ok := serviceInstalled(query, root, "dev-live"); ok {
		t.Errorf("no task: %q", name)
	}
	tasks["Broodforge-dev-live"] = asPipe(strings.ReplaceAll(taskText, "%ROOT%", `C:\Broodforge\other`))
	tasks["Broodforge"] = []byte("not xml")
	if name, ok := serviceInstalled(query, root, "dev-live"); ok {
		t.Errorf("another root's task: %q", name)
	}
	tasks["Broodforge"] = asPipe(strings.ReplaceAll(taskText, "%ROOT%", `c:\broodforge\DEV-LIVE`))
	if name, ok := serviceInstalled(query, root, "dev-live"); !ok || name != "Broodforge" {
		t.Errorf("the Broodforge task: %q %v", name, ok)
	}
	tasks["Broodforge-dev-live"] = asPipe(strings.ReplaceAll(taskText, "%ROOT%", `C:\Broodforge\dev-live`))
	if name, ok := serviceInstalled(query, root, "dev-live"); !ok || name != "Broodforge-dev-live" {
		t.Errorf("the instance's task: %q %v", name, ok)
	}
}

// TestPipeTextNonASCII: schtasks' piped /XML is single-byte text in the console's code page; a
// path outside ASCII, decoded from that code page (850 here), reads back as the program
// the definition names, so the read-back matches what was registered. ASCII and text with a byte
// order mark pass as they are.
func TestPipeTextNonASCII(t *testing.T) {
	program := "D:/Caf\u00e9/Programs/Broodforge/t1/bin/broodforge.exe"
	def := taskXML("t1", "C:/bf/root", program, "S-1-5-21-111-222-333-1001")
	// The pipe's bytes: the definition in code page 850, where e-acute is 0x82, no byte order mark.
	piped := []byte(strings.ReplaceAll(def, "\u00e9", "\x82"))
	got, err := pipeText(piped, 850)
	if err != nil {
		t.Fatal(err)
	}
	d, err := parseTaskXML(got)
	if err != nil {
		t.Fatal(err)
	}
	if !sameRoot(taskProgram(d.Command), program) || d.Arguments != bootArgs("C:/bf/root") {
		t.Errorf("read back %q %q, want %q", d.Command, d.Arguments, program)
	}
	// Taken as UTF-8, the same bytes do not read back as the program.
	if d, err := parseTaskXML(piped); err == nil && sameRoot(taskProgram(d.Command), program) {
		t.Errorf("the undecoded pipe read back as the program: the test proves nothing")
	}
	for _, b := range [][]byte{[]byte("<Task/>"), utf16File("<Task>\u00e9</Task>"), []byte("\xEF\xBB\xBF<Task>\u00e9</Task>")} {
		if got, err := pipeText(b, 850); err != nil || string(got) != string(b) {
			t.Errorf("pipeText(%q) = %q, %v", b, got, err)
		}
	}
	// A console in UTF-8 (65001) decodes UTF-8 as it is.
	if got, err := pipeText([]byte("Caf\u00e9"), 65001); err != nil || string(got) != "Caf\u00e9" {
		t.Errorf("65001: %q, %v", got, err)
	}
}
