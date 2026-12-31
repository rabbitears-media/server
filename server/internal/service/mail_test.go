package service_test

import (
	"sync"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/joincode"
	"github.com/rabbitears-media/server/server/internal/mail"
	"github.com/rabbitears-media/server/server/internal/serverinfo"
	"github.com/rabbitears-media/server/server/internal/service"
)

// slowSender holds each send until release is closed.
type slowSender struct {
	release chan struct{}
	mu      sync.Mutex
	sent    []mail.Message
}

func (s *slowSender) Send(_ mail.Server, m mail.Message) error {
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	return nil
}

// Drain lets a send in flight finish, and gives up on one that outlasts it.
func TestDrainWaitsForMailInFlight(t *testing.T) {
	d := dbtest.Open(t)
	s := service.New(d)
	info := serverinfo.New(d)
	must(t, info.Save("Home"))
	must(t, info.SetEmail(serverinfo.Email{Enabled: true, Host: "smtp.example.test", Port: 587, Encryption: serverinfo.STARTTLS, From: "tv@example.test"}))
	s.PublicURL = "https://tv.example.test"
	out := &slowSender{release: make(chan struct{})}
	s.Mail.Sender = out

	if !s.Mail.Drain(time.Second) {
		t.Fatal("nothing is sending")
	}
	s.Mail.Invite(&account.Account{Email: "ann@example.test"}, &joincode.JoinCode{Code: "abc"})
	if s.Mail.Drain(50 * time.Millisecond) {
		t.Fatal("a send in flight was not waited for")
	}
	go func() { time.Sleep(50 * time.Millisecond); close(out.release) }()
	if !s.Mail.Drain(5 * time.Second) {
		t.Fatal("the send did not end")
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.sent) != 1 || out.sent[0].To != "ann@example.test" {
		t.Fatalf("sent %+v", out.sent)
	}
}
