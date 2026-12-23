package driver

func DefaultBaseActions(model string) map[int]string {
	actions := make(map[int]string)
	for idx, name := range GetLayout(model).names {
		switch name {
		case "":
			continue
		case "RETURN":
			name = "ENTER"
		case "SHF_L":
			name = KeyShiftL
		case "SHF_R":
			name = KeyShiftR
		case "FN":
			name = KeyFn1
		case "MENU":
			name = KeyFn2
		}
		actions[idx] = name
	}
	switch model {
	case KEYBOARD_G65:
		actions[54] = "BRKTS_R"
	case KEYBOARD_A75:
		delete(actions, 99)
		actions[100] = KeyEnd
	}
	return actions
}

func DefaultFnKeys(model string) map[int]bool {
	return defaultActionKeys(DefaultFnActions(model))
}

func DefaultMenuKeys(model string) map[int]bool {
	return defaultActionKeys(DefaultMenuActions(model))
}

func defaultActionKeys(actions map[int]string) map[int]bool {
	if actions == nil {
		return nil
	}
	keys := make(map[int]bool, len(actions))
	for idx := range actions {
		keys[idx] = true
	}
	return keys
}

var defaultFnActions = map[string]map[int]string{
	KEYBOARD_G60: {
		21: "TILDE", 22: KeyF1, 23: KeyF2, 24: KeyF3, 25: KeyF4,
		26: KeyF5, 27: KeyF6, 28: KeyF7, 29: KeyF8, 30: KeyF9,
		31: KeyF10, 32: KeyF11, 33: KeyF12,
		44: KeyArrUp,
		52: KeyPrint, 53: KeyScrlk, 54: KeyPause,
		64: KeyArrLeft, 65: KeyArrDown, 66: KeyArrRight,
		72: KeyIns, 73: KeyHome, 74: KeyPgUp,
		86: KeyPrev, 87: KeyNext, 88: KeyPlay,
		89: KeyStop, 90: KeyMute,
		91: KeyVolDn, 92: KeyVolUp,
		93: KeyDel, 94: KeyEnd, 95: KeyPgDn,
		105: KeyCtrlL, 107: KeyAltL, 116: KeyFn1,
	},
	KEYBOARD_G65: {
		21: "TILDE", 22: KeyF1, 23: KeyF2, 24: KeyF3, 25: KeyF4,
		26: KeyF5, 27: KeyF6, 28: KeyF7, 29: KeyF8, 30: KeyF9,
		31: KeyF10, 32: KeyF11, 33: KeyF12,
		35: KeyDel,
		54: KeyPause,
		56: KeyHome,
		77: KeyPrint,
		86: KeyPrev, 87: KeyNext, 88: KeyPlay,
		89: KeyStop, 90: KeyMute,
		91: KeyVolDn, 92: KeyVolUp,
		98: KeyScrlk, 115: KeyFn1,
	},
}

var defaultMenuActions = map[string]map[int]string{
	KEYBOARD_G65: {
		46:  KeyLightModeSw,
		47:  "T",
		48:  KeyLightColorCycle,
		49:  KeyLightModeCycle,
		67:  KeyLightLumiDec,
		68:  KeyLightLumiInc,
		69:  KeyLightSpeedDec,
		70:  KeyLightSpeedInc,
		116: KeyFn2,
	},
	KEYBOARD_G60: {
		46:  KeyLightModeSw,
		47:  "T",
		48:  KeyLightColorCycle,
		49:  KeyLightModeCycle,
		67:  KeyLightLumiDec,
		68:  KeyLightLumiInc,
		69:  KeyLightSpeedDec,
		70:  KeyLightSpeedInc,
		117: KeyFn2,
	},
	KEYBOARD_G75: {
		42:  KeyLightColorCycle,
		98:  KeyLightLumiInc,
		119: KeyLightModePrev,
		120: KeyLightLumiDec,
		121: KeyLightModeNext,
	},
	KEYBOARD_A75: {
		42:  KeyLightColorCycle,
		98:  KeyLightLumiInc,
		119: KeyLightModePrev,
		120: KeyLightLumiDec,
		121: KeyLightModeNext,
	},
}

func DefaultFnActions(model string) map[int]string {
	if actions, ok := defaultFnActions[model]; ok {
		return actions
	}
	return nil
}

func DefaultMenuActions(model string) map[int]string {
	if actions, ok := defaultMenuActions[model]; ok {
		return actions
	}
	return nil
}
