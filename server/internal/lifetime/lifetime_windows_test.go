package lifetime

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/faketool"
)

// role makes the test binary the bound parent or its child.
const role = "LIFETIME_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(role) {
	case "parent":
		if err := BindChildren(); err != nil {
			fmt.Println(err)
			os.Exit(2)
		}
		child := exec.Command(os.Args[0]) //nolint:gosec // re-runs this test binary
		child.Env = append(os.Environ(), role+"=child")
		if err := child.Start(); err != nil {
			fmt.Println(err)
			os.Exit(2)
		}
		fmt.Println(child.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(0)
	case "child":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A child outlives no parent that bound it, however the parent ends.
func TestChildrenEndWithTheProcess(t *testing.T) {
	parent := exec.Command(os.Args[0]) //nolint:gosec // re-runs this test binary
	parent.Env = append(os.Environ(), role+"=parent")
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		_ = parent.Process.Kill()
		t.Fatalf("the parent printed %q", line)
	}
	t.Cleanup(func() { faketool.Kill(child) })
	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = parent.Wait()
	for deadline := time.Now().Add(5 * time.Second); faketool.Alive(child); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child outlived its killed parent")
		}
	}
}
