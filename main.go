package main

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	interval := flag.Duration("n", 2*time.Second, "Interval between updates")
	flag.Parse()

	cmdArgs := flag.Args()
	if len(cmdArgs) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: ./gowatch <cmd>")
		os.Exit(1)
	}

	const (
		hideCursor = "\033[?25l"
		showCursor = "\033[?25h"
		moveHome   = "\033[H"
		clearEOS   = "\033[J"
		reset      = "\033[0m"
	)

	// Setup Terminal State (Hide Cursor + Disable Echo)
	// NOTE: stty is standard on Linux/Mac and saves the arch-specific syscall
	// struct definitions.
	disableEcho()
	os.Stdout.WriteString(hideCursor)

	// Register restoring prior state on exit
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigChan
		enableEcho()
		os.Stdout.WriteString(showCursor)
		os.Exit(0)
	}()

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()

	// Regex to strip ANSI for length calculation
	ansiStrip := regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b]8;;.*?\x1b\\`)

	os.Stdout.WriteString(moveHome)
	os.Stdout.WriteString(clearEOS)
	var screenHash [32]byte
	for {
		rows, cols, err := getTermSize()
		if err != nil {
			rows, cols = 24, 80
		}
		fullCmd := strings.Join(cmdArgs, " ")
		cmd := exec.Command("sh", "-c", fullCmd)
		// Force standard tools to output color even though we are capturing output
		cmd.Env = append(os.Environ(), "TERM=xterm-256color", "FORCE_COLOR=1", "CLICOLOR_FORCE=1")
		output, _ := cmd.CombinedOutput()
		var visibleLines int
		var nextScreen bytes.Buffer
		for i, line := range bytes.Split(output, []byte("\n")) {
			// Strip ANSI to approximate number of visual characters
			cleanLine := ansiStrip.ReplaceAll(line, nil)
			lineLen := len(cleanLine)
			// Calculate wrapped height
			consumedRows := 1
			if cols > 0 && lineLen > 0 {
				consumedRows = (lineLen + int(cols) - 1) / int(cols)
			}
			if visibleLines+consumedRows > int(rows) {
				break
			}
			if i > 0 {
				nextScreen.WriteByte('\n')
			}
			nextScreen.Write(line)
			visibleLines += consumedRows
		}
		if nextScreenHash := sha256.Sum256(nextScreen.Bytes()); screenHash != nextScreenHash {
			// NOTE: Only redraw on change to minimize flickering
			os.Stdout.WriteString(moveHome)
			os.Stdout.WriteString(clearEOS)
			os.Stdout.WriteString(reset)
			os.Stdout.Write(nextScreen.Bytes())
			screenHash = nextScreenHash
		}
		<-ticker.C
	}
}

func disableEcho() {
	// We must attach Stdin to the command, otherwise stty errors with "Inappropriate ioctl"
	cmd := exec.Command("stty", "-echo")
	cmd.Stdin = os.Stdin
	_ = cmd.Run()
}

func enableEcho() {
	cmd := exec.Command("stty", "echo")
	cmd.Stdin = os.Stdin
	_ = cmd.Run()
}

func getTermSize() (rows, cols uint16, err error) {
	var ws struct {
		Row    uint16
		Col    uint16
		Xpixel uint16
		Ypixel uint16
	}
	// Syscall is faster and cleaner than shelling out to stty every loop
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		uintptr(syscall.Stdout),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 {
		return 0, 0, errno
	}
	return ws.Row, ws.Col, nil
}
