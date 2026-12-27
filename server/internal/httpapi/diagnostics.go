package httpapi

import (
	"context"
	"io"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/diagnostics"
)

// DownloadDiagnosticReport streams the anonymized report, in which the
// calling admin keeps their own name, email and id.
func (s *Server) DownloadDiagnosticReport(ctx context.Context, _ api.DownloadDiagnosticReportRequestObject) (api.DownloadDiagnosticReportResponseObject, error) {
	a := caller(ctx).account
	rep, err := diagnostics.New(ctx, s.diagnosticSources(&diagnostics.Admin{ID: a.ID, Name: a.Name, Email: a.Email}))
	if err != nil {
		return nil, err
	}
	audit(ctx, "Downloaded a diagnostic report")
	pr, pw := io.Pipe()
	// The request's context ends when the response is written or the
	// client goes, which stops the writer either way.
	go func() { pw.CloseWithError(rep.Write(ctx, pw)) }()
	name := `attachment; filename="` + rep.FileName() + `"`
	return api.DownloadDiagnosticReport200ApplicationzipResponse{Body: pr, Headers: api.DownloadDiagnosticReport200ResponseHeaders{ContentDisposition: &name}}, nil
}

func (s *Server) diagnosticSources(admin *diagnostics.Admin) diagnostics.Sources {
	return diagnostics.Sources{DB: s.svc.DB, DBPath: s.svc.DatabasePath, DataDir: s.svc.DataDir, PublicURL: s.svc.PublicURL, Port: s.svc.Port,
		Version: s.version, Admin: admin, Started: s.svc.Started, Engine: s.svc.Playback.Engine, Decisions: &s.svc.Playback.Recent, Watcher: s.svc.Watcher}
}
