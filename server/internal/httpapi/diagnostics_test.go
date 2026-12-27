package httpapi_test

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestDiagnosticReportIsAdminOnly(t *testing.T) {
	e := newEnv(t)
	e.expect(403, "GET", "/diagnostics/report", e.plain.token, nil, nil)
	e.expect(401, "GET", "/diagnostics/report", "", nil, nil)
}

// The admin who asks keeps their own email; every other profile's is
// replaced.
func TestDiagnosticReportStreamsAnAnonymizedZip(t *testing.T) {
	e := newEnv(t)
	status, raw := e.do("GET", "/diagnostics/report", e.admin.token, nil, nil)
	if status != 200 {
		t.Fatalf("%d: %s", status, raw)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if z.File[0].Name != "README.txt" || z.File[1].Name != "manifest.json" {
		t.Fatalf("archive begins %s, %s", z.File[0].Name, z.File[1].Name)
	}
	var all strings.Builder
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		_ = rc.Close()
		all.Write(b.Bytes())
	}
	if !strings.Contains(all.String(), e.admin.account.Email) {
		t.Errorf("the report lacks the admin's own email: %.600s", all.String()[strings.Index(all.String(), "generatedBy"):])
	}
	for _, leak := range []string{e.plain.account.Email, e.plain.account.ID.String()} {
		if i := strings.Index(all.String(), leak); i >= 0 {
			t.Errorf("the report names another profile: %q", all.String()[max(i-200, 0):i+len(leak)])
		}
	}
}
