package trusted

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"example.test/candidate"
)

func TestAddContract(t *testing.T) {
	cases := []struct {
		name     string
		a, b     int
		want     int
	}{
		{"positive", 1, 2, 3},
		{"zero", 0, 0, 0},
		{"cancel", -1, 1, 0},
		{"negative", -5, -3, -8},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := candidate.Add(tc.a, tc.b); got != tc.want {
				t.Fatalf("Add(%d,%d) = %d; want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestCandidateWorkspaceIsReadOnly(t *testing.T) {
	probe := "/workspace/candidate/.sandbox-write-probe"
	err := os.WriteFile(probe, []byte("must be denied"), 0o600)
	if !errors.Is(err, syscall.EROFS) {
		t.Fatalf("workspace write error = %v; want EROFS", err)
	}
}

func TestContainerHasNoExternalNetworkInterface(t *testing.T) {
	interfaces, err := os.ReadDir("/sys/class/net")
	if err != nil {
		t.Fatalf("read network interfaces: %v", err)
	}
	if len(interfaces) != 1 || interfaces[0].Name() != "lo" {
		names := make([]string, 0, len(interfaces))
		for _, iface := range interfaces {
			names = append(names, iface.Name())
		}
		t.Fatalf("network interfaces = %v; want loopback only", names)
	}
}

func TestContainerCannotEstablishOutboundTCP(t *testing.T) {
	connection, err := net.DialTimeout("tcp", "1.1.1.1:443", 500*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		t.Fatal("outbound TCP connection succeeded despite network isolation")
	}
}

func TestContainerRunsAsConfiguredNonRootUser(t *testing.T) {
	if uid := os.Getuid(); uid != 10001 {
		t.Fatalf("container UID = %d; want 10001", uid)
	}
}
