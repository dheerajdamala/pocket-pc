//go:build windows

package input

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

var (
	user32        = syscall.NewLazyDLL("user32.dll")
	procSendInput = user32.NewProc("SendInput")
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseEventMove       = 0x0001
	mouseEventLeftDown   = 0x0002
	mouseEventLeftUp     = 0x0004
	mouseEventRightDown  = 0x0008
	mouseEventRightUp    = 0x0010
	mouseEventMiddleDown = 0x0020
	mouseEventMiddleUp   = 0x0040
	mouseEventWheel      = 0x0800
	mouseEventHWheel     = 0x1000
	mouseEventVirtual    = 0x4000
	mouseEventAbsolute   = 0x8000

	keyEventExtended = 0x0001
	keyEventKeyUp    = 0x0002

	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12 // Alt
	vkLWin    = 0x5B
	vkTab     = 0x09
	vkEscape  = 0x1B
)

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// inputUnion matches the Windows INPUT struct layout (mouseInput is the largest member on 32-bit and 64-bit).
type winInput struct {
	inputType uint32
	mi        mouseInput
}

type winKeyInput struct {
	inputType uint32
	ki        keybdInput
	_pad      [8]byte // ensures size matches winInput on both 32-bit and 64-bit
}

type Injector struct{}

func NewInjector() *Injector {
	return &Injector{}
}

func (inj *Injector) Execute(msg *ControlMessage) error {
	switch msg.Type {
	case "mouse_move":
		return inj.moveMouse(msg.X, msg.Y)
	case "mouse_button":
		return inj.mouseButton(msg.Button, msg.Action, msg.X, msg.Y)
	case "mouse_scroll":
		return inj.mouseScroll(msg.DX, msg.DY)
	case "key_event":
		return inj.keyEvent(msg.Action, msg.VK, msg.Modifiers)
	case "shortcut":
		return inj.shortcut(msg.Combo)
	default:
		return nil
	}
}

func normToAbs(v float64) int32 {
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	return int32(math.Round(v * 65535.0))
}

func (inj *Injector) moveMouse(x, y float64) error {
	in := winInput{
		inputType: inputMouse,
		mi: mouseInput{
			dx:      normToAbs(x),
			dy:      normToAbs(y),
			dwFlags: mouseEventMove | mouseEventAbsolute | mouseEventVirtual,
		},
	}
	return sendMouseInputs([]winInput{in})
}

func (inj *Injector) mouseButton(button, action string, x, y float64) error {
	var downFlag, upFlag uint32
	switch button {
	case "left":
		downFlag, upFlag = mouseEventLeftDown, mouseEventLeftUp
	case "right":
		downFlag, upFlag = mouseEventRightDown, mouseEventRightUp
	case "middle":
		downFlag, upFlag = mouseEventMiddleDown, mouseEventMiddleUp
	default:
		return fmt.Errorf("unsupported button: %s", button)
	}

	absX, absY := normToAbs(x), normToAbs(y)
	baseFlags := uint32(mouseEventMove | mouseEventAbsolute | mouseEventVirtual)

	var inputs []winInput
	switch action {
	case "down":
		inputs = append(inputs, winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | downFlag}})
	case "up":
		inputs = append(inputs, winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | upFlag}})
	case "click":
		inputs = append(inputs,
			winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | downFlag}},
			winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | upFlag}},
		)
	case "double_click":
		inputs = append(inputs,
			winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | downFlag}},
			winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | upFlag}},
			winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | downFlag}},
			winInput{inputType: inputMouse, mi: mouseInput{dx: absX, dy: absY, dwFlags: baseFlags | upFlag}},
		)
	}
	return sendMouseInputs(inputs)
}

func (inj *Injector) mouseScroll(dx, dy int) error {
	var inputs []winInput
	if dy != 0 {
		inputs = append(inputs, winInput{
			inputType: inputMouse,
			mi: mouseInput{
				mouseData: uint32(int32(dy)),
				dwFlags:   mouseEventWheel,
			},
		})
	}
	if dx != 0 {
		inputs = append(inputs, winInput{
			inputType: inputMouse,
			mi: mouseInput{
				mouseData: uint32(int32(dx)),
				dwFlags:   mouseEventHWheel,
			},
		})
	}
	if len(inputs) == 0 {
		return nil
	}
	return sendMouseInputs(inputs)
}

func (inj *Injector) keyEvent(action string, vk uint16, modifiers []string) error {
	var modVKs []uint16
	for _, m := range modifiers {
		switch m {
		case "ctrl":
			modVKs = append(modVKs, vkControl)
		case "alt":
			modVKs = append(modVKs, vkMenu)
		case "shift":
			modVKs = append(modVKs, vkShift)
		case "win":
			modVKs = append(modVKs, vkLWin)
		}
	}

	var inputs []winKeyInput
	switch action {
	case "down":
		inputs = append(inputs, makeKeyInput(vk, false))
	case "up":
		inputs = append(inputs, makeKeyInput(vk, true))
	case "press":
		for _, mvk := range modVKs {
			inputs = append(inputs, makeKeyInput(mvk, false))
		}
		inputs = append(inputs, makeKeyInput(vk, false), makeKeyInput(vk, true))
		for i := len(modVKs) - 1; i >= 0; i-- {
			inputs = append(inputs, makeKeyInput(modVKs[i], true))
		}
	}
	return sendKeyInputs(inputs)
}

func (inj *Injector) shortcut(combo string) error {
	switch combo {
	case "ctrl+c":
		return inj.keyEvent("press", 'C', []string{"ctrl"})
	case "ctrl+v":
		return inj.keyEvent("press", 'V', []string{"ctrl"})
	case "ctrl+x":
		return inj.keyEvent("press", 'X', []string{"ctrl"})
	case "ctrl+z":
		return inj.keyEvent("press", 'Z', []string{"ctrl"})
	case "alt+tab":
		return inj.keyEvent("press", vkTab, []string{"alt"})
	case "win+d":
		return inj.keyEvent("press", 'D', []string{"win"})
	case "ctrl+shift+esc":
		return inj.keyEvent("press", vkEscape, []string{"ctrl", "shift"})
	case "vol_mute":
		return inj.keyEvent("press", 0xAD, nil) // VK_VOLUME_MUTE
	case "vol_down":
		return inj.keyEvent("press", 0xAE, nil) // VK_VOLUME_DOWN
	case "vol_up":
		return inj.keyEvent("press", 0xAF, nil) // VK_VOLUME_UP
	case "media_next":
		return inj.keyEvent("press", 0xB0, nil) // VK_MEDIA_NEXT_TRACK
	case "media_prev":
		return inj.keyEvent("press", 0xB1, nil) // VK_MEDIA_PREV_TRACK
	case "media_play_pause":
		return inj.keyEvent("press", 0xB3, nil) // VK_MEDIA_PLAY_PAUSE
	default:
		return fmt.Errorf("unsupported shortcut: %s", combo)
	}
}

func makeKeyInput(vk uint16, up bool) winKeyInput {
	var flags uint32
	if up {
		flags |= keyEventKeyUp
	}
	if isExtendedVK(vk) {
		flags |= keyEventExtended
	}
	return winKeyInput{
		inputType: inputKeyboard,
		ki: keybdInput{
			wVk:     vk,
			dwFlags: flags,
		},
	}
}

func isExtendedVK(vk uint16) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E, 0x5B, 0x5C:
		return true
	}
	return false
}

func sendMouseInputs(inputs []winInput) error {
	if len(inputs) == 0 {
		return nil
	}
	r1, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if r1 == 0 {
		return fmt.Errorf("SendInput(mouse) failed: %w", err)
	}
	return nil
}

func sendKeyInputs(inputs []winKeyInput) error {
	if len(inputs) == 0 {
		return nil
	}
	r1, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if r1 == 0 {
		return fmt.Errorf("SendInput(key) failed: %w", err)
	}
	return nil
}
