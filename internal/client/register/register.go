// Package register handles client registration and check-in with the
// novabot server over HTTP.
package register

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"novabot/internal/wol"
)

// Registration is the identity a client reports to the server.
type Registration struct {
	Hostname  string          `json:"hostname"`
	MAC       string          `json:"mac"`
	IP        string          `json:"ip"`
	BootAddr  string          `json:"boot_addr"`
	BootToken string          `json:"boot_token"`
	Entries   []wol.BootEntry `json:"entries"`
	Default   string          `json:"default,omitempty"`
}

// CheckinReply is the server's response to a check-in request.
type CheckinReply struct {
	Action string `json:"action"`
	ID     string `json:"id"`
	Source string `json:"source"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// Register POSTs this machine's identity and GRUB entries to the server.
// The server upserts the WoL device whose MAC matches, storing boot address,
// token, entries, and default for the pending-boot flow.
func Register(serverAddr string, httpPort int, reg Registration) error {
	url := fmt.Sprintf("http://%s:%d/api/wol/boot-register", serverAddr, httpPort)

	body, err := json.Marshal(reg)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, buf.String())
	}
	return nil
}

// Checkin asks the server whether a pending boot exists for this MAC.
// Returns the pending boot action if one exists, or action "none".
func Checkin(serverAddr string, httpPort int, mac, hostname string) (*CheckinReply, error) {
	url := fmt.Sprintf("http://%s:%d/api/wol/boot-checkin", serverAddr, httpPort)
	body, _ := json.Marshal(map[string]string{
		"mac":      mac,
		"hostname": hostname,
	})

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var reply CheckinReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return nil, err
	}
	return &reply, nil
}

// LocalIP returns the LAN IP used for outbound traffic.
func LocalIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

// LocalMAC returns the MAC of the interface whose IP matches our
// outbound source. Empty on failure.
func LocalMAC() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	target := conn.LocalAddr().(*net.UDPAddr).IP

	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ipnet.IP.Equal(target) {
				return ifc.HardwareAddr.String()
			}
		}
	}
	return ""
}

// Hostname returns the system hostname.
func Hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return h
}
