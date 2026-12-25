package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Started by the Service Control Manager, the server reports itself running
// and shuts down cleanly when the service is stopped.
func TestRunsAsAWindowsService(t *testing.T) {
	m, err := mgr.Connect()
	if err != nil {
		t.Skip("installing a service takes an administrator: ", err)
	}
	defer func() { _ = m.Disconnect() }()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	name := "rabbit-ears-test-" + strconv.Itoa(os.Getpid())
	s, err := m.CreateService(name, os.Args[0], mgr.Config{DisplayName: name, StartType: mgr.StartManual}, "-test.run=^TestHelperServer$")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Delete(); _ = s.Close() }()
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+name, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	err = k.SetStringsValue("Environment", []string{"RABBIT_EARS_TEST_SERVER=1", "RABBIT_EARS_DB=" + filepath.Join(t.TempDir(), "t.db"),
		"RABBIT_EARS_PORT=" + itoa(port), "RABBIT_EARS_TMDB_KEY="})
	_ = k.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := func() bool {
		st, err := s.Query()
		return err == nil && st.State == svc.Stopped
	}
	t.Cleanup(func() {
		if !stopped() {
			_, _ = s.Control(svc.Stop)
		}
	})
	client := &http.Client{Timeout: time.Second}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if res, err := client.Get("http://127.0.0.1:" + itoa(port) + "/api/v2/health"); err == nil {
			_ = res.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the service never answered")
		}
	}
	if st, err := s.Query(); err != nil || st.State != svc.Running {
		t.Fatalf("state %v, %v", st.State, err)
	}
	if _, err := s.Control(svc.Stop); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); !stopped(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still running 20 s after Stop")
		}
	}
	if st, _ := s.Query(); st.Win32ExitCode != 0 {
		t.Fatalf("exit code %d", st.Win32ExitCode)
	}
}
