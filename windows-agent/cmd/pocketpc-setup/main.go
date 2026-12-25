//go:build windows

package main

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

//go:embed pocketpc-agent.exe
var agentBinary []byte

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	procMessageBox = user32.NewProc("MessageBoxW")
)

const (
	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconInformation = 0x00000040
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	idYes             = 6
)

func msgBox(title, text string, flags uintptr) uintptr {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	r1, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return r1
}

func main() {
	answer := msgBox(
		"PocketPC Setup",
		"Install PocketPC Agent on this Windows PC?\n\n"+
			"• Installs to your user folder (%LOCALAPPDATA%\\PocketPC)\n"+
			"• Runs in the background only for paired Android devices\n"+
			"• Does NOT disable Windows Defender, Firewall, or UAC\n\n"+
			"Click Yes to install, or No to cancel.",
		mbYesNo|mbIconQuestion,
	)
	if answer != idYes {
		return
	}

	localApp := os.Getenv("LOCALAPPDATA")
	if localApp == "" {
		msgBox("PocketPC Setup", "Could not locate LOCALAPPDATA directory.", mbOK|mbIconError)
		os.Exit(1)
	}
	installDir := filepath.Join(localApp, "PocketPC")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		msgBox("PocketPC Setup", fmt.Sprintf("Failed to create folder:\n%v", err), mbOK|mbIconError)
		os.Exit(1)
	}

	// Stop any running agent before overwriting
	stopCmd := exec.Command("taskkill", "/F", "/IM", "pocketpc-agent.exe")
	stopCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = stopCmd.Run()

	agentPath := filepath.Join(installDir, "pocketpc-agent.exe")
	if err := os.WriteFile(agentPath, agentBinary, 0o755); err != nil {
		msgBox("PocketPC Setup", fmt.Sprintf("Failed to write pocketpc-agent.exe:\n%v", err), mbOK|mbIconError)
		os.Exit(1)
	}

	// Default production signaling URL (Render TLS WebSocket)
	sigURL := "wss://pocketpc-signaling.onrender.com/ws"
	cfgPath := filepath.Join(installDir, "signaling_url.txt")
	if data, err := os.ReadFile(cfgPath); err == nil && len(data) > 0 && string(data) != "ws://10.147.171.252:8443/ws" {
		sigURL = string(data)
	} else {
		_ = os.WriteFile(cfgPath, []byte(sigURL), 0o644)
	}

	autoStart := msgBox(
		"PocketPC Auto-Start",
		"Start PocketPC automatically whenever you sign into Windows?\n\n"+
			"You can disable this anytime by running uninstall.ps1.",
		mbYesNo|mbIconQuestion,
	) == idYes

	if autoStart {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
		if err == nil {
			_ = k.SetStringValue("PocketPCAgent", fmt.Sprintf(`"%s" --signaling "%s"`, agentPath, sigURL))
			_ = k.Close()
		}
	}

	// On first run, open the PocketPC Control UI window directly (with one-click Show Pairing QR button!).
	// On future Windows logins, HKCU\...\Run launches silently in the background.
	startCmd := exec.Command(agentPath, "--ui", "--signaling", sigURL)
	startCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := startCmd.Start(); err != nil {
		msgBox("PocketPC Setup", fmt.Sprintf("Installed, but failed to start agent:\n%v", err), mbOK|mbIconError)
		os.Exit(1)
	}

	msg := fmt.Sprintf("PocketPC is installed and running!\n\n"+
		"Location: %s\nSignaling: %s\n\n"+
		"The PocketPC control window has opened. Click \"Show Pairing QR\" to link any phone from any network worldwide!",
		agentPath, sigURL)
	msgBox("PocketPC Installed", msg, mbOK|mbIconInformation)
}
