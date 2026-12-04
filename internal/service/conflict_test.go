package service

import "testing"

func TestConflictService(t *testing.T) {
	for _, c := range []struct {
		name, bin string
		want      bool
	}{
		{"GoodbyeDPI", `"C:\Tools\goodbyedpi\x86_64\goodbyedpi.exe" -9 --blacklist list.txt`, true},
		{"winws1", `C:\zapret\bin\winws.exe --wf-tcp=443`, true},
		{"zapret", `C:\nssm\nssm.exe`, true},
		{"MyTool", `"C:\Program Files\Thing\goodbyedpi.exe" -5`, true},
		{"Backup", `"C:\goodbyedpi.exe-backups\backup.exe" run`, false},
		{"Other", `C:\Apps\goodbyedpi.exe.old\svc.exe`, false},
		{"Spooler", `C:\Windows\System32\spoolsv.exe`, false},
	} {
		if got := conflictService(c.name, c.bin); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.name, c.bin, got, c.want)
		}
	}
}
