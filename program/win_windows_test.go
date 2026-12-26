package main

import (
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A window of a program named like the game shows a drawn strip: listing, choosing and reading go through real Windows calls.
func TestReadsWindow(t *testing.T) {
	if os.Getenv("METROPULT_SCREEN") == "" {
		t.Skip("METROPULT_SCREEN is not set: needs a desktop")
	}
	dir := t.TempDir()
	want := demoData(3*time.Second, 7)
	f := newFrame(900, 600)
	drawStrip(f, want, 700, 500, outerCols*4, outerRows*4)
	m := image.NewRGBA(image.Rect(0, 0, f.W, f.H))
	for p := 0; p < len(f.Pix); p += 4 {
		m.Pix[p], m.Pix[p+1], m.Pix[p+2], m.Pix[p+3] = f.Pix[p+2], f.Pix[p+1], f.Pix[p], 255
	}
	pic, err := os.Create(filepath.Join(dir, "strip.png"))
	if err != nil {
		t.Fatal(err)
	}
	png.Encode(pic, m)
	pic.Close()
	shell, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"))
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "RobloxPlayerBeta.exe")
	if err := os.WriteFile(exe, shell, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", `
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$w = New-Object Windows.Forms.Form
$w.Text = 'Roblox'; $w.AutoScaleMode = 'None'; $w.TopMost = $true
$w.StartPosition = 'Manual'; $w.Location = '20,20'; $w.ClientSize = '900,600'
$b = New-Object Windows.Forms.PictureBox
$b.Dock = 'Fill'; $b.Image = [Drawing.Image]::FromFile($env:STRIP)
$w.Controls.Add($b)
[Windows.Forms.Application]::Run($w)`)
	cmd.Env = append(os.Environ(), "STRIP="+pic.Name())
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	e := newEngine(defaultProfile(), &fakeKeys{}, "")
	e.start(openCapture, listSessions)
	defer e.stop()
	for i := 0; i < 300; i++ {
		if s := e.fresh(); s != nil {
			x := parse(want)
			if s.Counter != x.Counter || s.V["speed"] != x.V["speed"] {
				t.Fatal("read", s.Counter, s.V["speed"], "want", x.Counter, x.V["speed"])
			}
			t.Log("session:", e.snapshot().Sessions, "in front:", winKeys{}.GameInFront(e.current()))
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("not read: ", e.snapshot().Status, e.snapshot().Sessions)
}
