//go:build windows

package main

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

//go:embed pocketpc-agent.exe
var agentBinary []byte

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	shell32        = syscall.NewLazyDLL("shell32.dll")
	ole32          = syscall.NewLazyDLL("ole32.dll")
	procMessageBox = user32.NewProc("MessageBoxW")
	procBrowseDir  = shell32.NewProc("SHBrowseForFolderW")
	procPathFromID = shell32.NewProc("SHGetPathFromIDListW")
	procCoTaskFree = ole32.NewProc("CoTaskMemFree")
)

const (
	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconInformation = 0x00000040
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	idYes             = 6
	bifReturnOnlyDirs = 0x0001
	bifNewDialogStyle = 0x0040
	maxPath           = 260
)

type browseInfo struct {
	HwndOwner      uintptr
	PidlRoot       uintptr
	PszDisplayName *uint16
	LpszTitle      *uint16
	UlFlags        uint32
	Lpfn           uintptr
	LParam         uintptr
	IImage         int32
}

func msgBox(title, text string, flags uintptr) uintptr {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	r1, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return r1
}

func pickInstallFolder(defaultDir string) (string, bool) {
	choice := msgBox(
		"PocketPC Setup — Install Location",
		fmt.Sprintf("Default install location:\n%s\n\nClick YES to install here, or NO to choose a custom folder.", defaultDir),
		mbYesNo|mbIconQuestion,
	)
	if choice == idYes {
		return defaultDir, true
	}

	title, _ := syscall.UTF16PtrFromString("Choose where to install PocketPC")
	displayBuf := make([]uint16, maxPath)
	bi := browseInfo{
		PszDisplayName: &displayBuf[0],
		LpszTitle:      title,
		UlFlags:        bifReturnOnlyDirs | bifNewDialogStyle,
	}
	pidl, _, _ := procBrowseDir.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return "", false
	}
	defer procCoTaskFree.Call(pidl)

	pathBuf := make([]uint16, maxPath)
	ok, _, _ := procPathFromID.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0])))
	if ok == 0 {
		return "", false
	}
	chosen := strings.TrimSpace(syscall.UTF16ToString(pathBuf))
	if chosen == "" {
		return "", false
	}
	return filepath.Join(chosen, "PocketPC"), true
}

func createShortcut(lnkPath, targetExe, args, workDir string) {
	ps := fmt.Sprintf(
		`$s=(New-Object -COM WScript.Shell).CreateShortcut('%s');$s.TargetPath='%s';$s.Arguments='%s';$s.WorkingDirectory='%s';$s.Save()`,
		strings.ReplaceAll(lnkPath, "'", "''"),
		strings.ReplaceAll(targetExe, "'", "''"),
		strings.ReplaceAll(args, "'", "''"),
		strings.ReplaceAll(workDir, "'", "''"),
	)
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func main() {
	answer := msgBox(
		"PocketPC Setup",
		"Welcome to PocketPC Setup!\n\n"+
			"• Installs the PocketPC Windows app & background agent\n"+
			"• Creates Desktop & Start Menu shortcuts\n"+
			"• Opens the PocketPC control app with one-click QR pairing\n"+
			"• Does NOT disable Windows Defender, Firewall, or UAC\n\n"+
			"Click Yes to continue, or No to cancel.",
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
	defaultDir := filepath.Join(localApp, "PocketPC")
	installDir, ok := pickInstallFolder(defaultDir)
	if !ok {
		return
	}
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		msgBox("PocketPC Setup", fmt.Sprintf("Failed to create folder:\n%v", err), mbOK|mbIconError)
		os.Exit(1)
	}

	// Stop any running agent and wait briefly for Windows to release the file handle
	stopCmd := exec.Command("taskkill", "/F", "/IM", "pocketpc-agent.exe")
	stopCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = stopCmd.Run()

	agentPath := filepath.Join(installDir, "pocketpc-agent.exe")
	var writeErr error
	for i := 0; i < 6; i++ {
		writeErr = os.WriteFile(agentPath, agentBinary, 0o755)
		if writeErr == nil {
			break
		}
		_ = exec.Command("timeout", "/T", "1", "/NOBREAK").Run()
	}
	if writeErr != nil {
		msgBox("PocketPC Setup", fmt.Sprintf("Failed to write pocketpc-agent.exe:\n%v", writeErr), mbOK|mbIconError)
		os.Exit(1)
	}

	if hasBundledFFmpeg() {
		if err := extractFFmpeg(installDir); err != nil {
			msgBox("PocketPC Setup", fmt.Sprintf("Failed to extract bundled ffmpeg.exe:\n%v", err), mbOK|mbIconError)
			os.Exit(1)
		}
	}

	// Default production signaling URL (Render TLS WebSocket)
	sigURL := "wss://pocketpc-signaling.onrender.com/ws"
	cfgPath := filepath.Join(installDir, "signaling_url.txt")
	if data, err := os.ReadFile(cfgPath); err == nil && len(data) > 0 && string(data) != "ws://10.147.171.252:8443/ws" {
		sigURL = strings.TrimSpace(string(data))
	} else {
		_ = os.WriteFile(cfgPath, []byte(sigURL), 0o644)
	}

	// Create Desktop & Start Menu shortcuts so user can launch the PocketPC app anytime
	uiArgs := fmt.Sprintf(`--ui --signaling "%s"`, sigURL)
	if userProfile := os.Getenv("USERPROFILE"); userProfile != "" {
		createShortcut(filepath.Join(userProfile, "Desktop", "PocketPC.lnk"), agentPath, uiArgs, installDir)
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		programsDir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
		createShortcut(filepath.Join(programsDir, "PocketPC.lnk"), agentPath, uiArgs, installDir)
	}

	autoStart := msgBox(
		"PocketPC Auto-Start",
		"Start PocketPC automatically in the background whenever you sign into Windows?\n\n"+
			"You can open the PocketPC control app anytime from your Desktop or Start Menu.",
		mbYesNo|mbIconQuestion,
	) == idYes

	if autoStart {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
		if err == nil {
			_ = k.SetStringValue("PocketPCAgent", fmt.Sprintf(`"%s" --signaling "%s"`, agentPath, sigURL))
			_ = k.Close()
		}
	}

	// Launch PocketPC control app window immediately
	startCmd := exec.Command(agentPath, "--ui", "--signaling", sigURL)
	startCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := startCmd.Start(); err != nil {
		msgBox("PocketPC Setup", fmt.Sprintf("Installed, but failed to launch app:\n%v", err), mbOK|mbIconError)
		os.Exit(1)
	}

	extra := ""
	if hasBundledFFmpeg() {
		extra = "\nBundled video/audio engine included (no extra installs needed)."
	}
	msgBox(
		"PocketPC Installed",
		fmt.Sprintf("PocketPC is installed and open!\n\nLocation: %s%s\nDesktop & Start Menu shortcuts created.\n\nClick \"Show Pairing QR\" inside the app to link any phone worldwide!", installDir, extra),
		mbOK|mbIconInformation,
	)
}
