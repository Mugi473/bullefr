package main

// Chiffrement DPAPI : seul ce compte Windows peut relire la clé.
import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

type blob struct {
	n uint32
	p *byte
}

var crypt = syscall.NewLazyDLL("crypt32.dll")
var free = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")

func dpapi(name string, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("vide")
	}
	in, out := blob{uint32(len(b)), &b[0]}, blob{}
	r, _, e := crypt.NewProc(name).Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, e
	}
	res := append([]byte(nil), unsafe.Slice(out.p, out.n)...)
	free.Call(uintptr(unsafe.Pointer(out.p)))
	return res, nil
}
func protect(b []byte) ([]byte, error)   { return dpapi("CryptProtectData", b) }
func unprotect(b []byte) ([]byte, error) { return dpapi("CryptUnprotectData", b) }

// Fenêtre Windows de choix de dossier
func pickFolder() string {
	c := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", `[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Windows.Forms; $o=New-Object Windows.Forms.Form -Property @{TopMost=$true;ShowInTaskbar=$false}; $d=New-Object Windows.Forms.FolderBrowserDialog; $d.Description='Dossier de tes mangas et comics'; if($d.ShowDialog($o) -eq 'OK'){[Console]::Out.Write($d.SelectedPath)}`)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	b, _ := c.Output()
	return strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
}

// Ollama s'installe par défaut dans le dossier de l'utilisateur
func ollamaExe() string {
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Ollama", "ollama app.exe")
	if _, e := os.Stat(p); e != nil {
		return ""
	}
	return p
}
func hasOllama() bool { return ollamaExe() != "" }
func startOllama() bool {
	p := ollamaExe()
	return p != "" && exec.Command(p, "hidden").Start() == nil
}
func openSite(u string) { exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start() }
