// Export and apply the portable subset of Rex preferences on macOS.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

const domain = "com.superlogical.rex"
const file = "tools/rex/settings.json"
const startup = "/usr/bin/env /opt/homebrew/bin/mise exec aqua:fish-shell/fish-shell -- fish --login --interactive"

// Keep the plist type even when JSON encodes an integral real as a number.
var kinds = map[string]string{
	"Workspace.activityGrouping":                        "string",
	"Workspace.animationStyle":                          "string",
	"Workspace.appearance":                              "string",
	"Workspace.cursorShader":                            "string",
	"Workspace.cursorShadersEnabled":                    "bool",
	"Workspace.customThemes":                            "data",
	"Workspace.darkThemeID":                             "string",
	"Workspace.experiments.isAdvancedAppearanceEnabled": "bool",
	"Workspace.experiments.terminalGridAnchor":          "string",
	"Workspace.experiments.usesNewQuickSwitcher":        "bool",
	"Workspace.floatingTaskbarCorner":                   "string",
	"Workspace.interfaceStyle":                          "string",
	"Workspace.lightThemeID":                            "string",
	"Workspace.paneDensity":                             "string",
	"Workspace.paneHeaderVisibility":                    "string",
	"Workspace.showsActivePaneBorder":                   "bool",
	"Workspace.showsPaneHeaders":                        "bool",
	"Workspace.sidebarPosition":                         "string",
	"Workspace.tabBarEdge":                              "string",
	"Workspace.tabIconTintMode":                         "string",
	"Workspace.tabStyle":                                "string",
	"Workspace.terminalBoldBrightColors":                "string",
	"Workspace.terminalCellHeightPercent":               "float",
	"Workspace.terminalCharacterSpacing":                "string",
	"Workspace.terminalCursorBlinkIntervalMilliseconds": "int",
	"Workspace.terminalCursorBlinkUsesCustomInterval":   "bool",
	"Workspace.terminalCursorRounded":                   "bool",
	"Workspace.terminalCursorStyle":                     "string",
	"Workspace.terminalCursorStyleForced":               "bool",
	"Workspace.terminalCursorThickness":                 "float",
	"Workspace.terminalFontName":                        "string",
	"Workspace.terminalFontPointSize":                   "float",
	"Workspace.terminalFontSmoothing":                   "bool",
	"Workspace.terminalImproveTextContrast":             "bool",
	"Workspace.terminalPaddingColor":                    "string",
	"Workspace.terminalPaddingX":                        "float",
	"Workspace.terminalPaddingY":                        "float",
	"Workspace.terminalSmoothCursorMovement":            "bool",
	"Workspace.terminalSmoothScrolling":                 "bool",
	"Workspace.terminalStartupCommand":                  "string",
	"Workspace.terminalUseThemePalette":                 "bool",
	"Workspace.terminalUsesBoldFace":                    "bool",
	"Workspace.terminalUsesDisplayP3":                   "bool",
	"Workspace.terminalUsesItalicFace":                  "bool",
	"Workspace.tintsPanesWithProgramBackground":         "bool",
	"Workspace.toolbarBehavior":                         "string",
}

type settings map[string]any

func read(name string) (settings, error) {
	raw, err := exec.Command("/usr/bin/defaults", "export", name, "-").Output()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	var root struct {
		Dict struct {
			Entries []struct {
				XMLName xml.Name
				Text    string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	out := settings{}
	entries := root.Dict.Entries
	for i := 0; i < len(entries); i += 2 {
		if entries[i].XMLName.Local != "key" || i+1 >= len(entries) {
			return nil, errors.New("invalid plist dictionary")
		}
		key := entries[i].Text
		if kinds[key] == "" {
			continue
		}
		v := entries[i+1]
		switch v.XMLName.Local {
		case "string":
			out[key] = v.Text
		case "true", "false":
			out[key] = v.XMLName.Local == "true"
		case "real", "integer":
			if (v.XMLName.Local == "real") != (kinds[key] == "float") {
				return nil, fmt.Errorf("unexpected numeric type for %s", key)
			}
			out[key] = json.Number(v.Text)
		case "data":
			data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(v.Text), ""))
			if err != nil || !json.Valid(data) {
				return nil, fmt.Errorf("invalid data for %s", key)
			}
			var themes any
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			if err := decoder.Decode(&themes); err != nil {
				return nil, err
			}
			out[key] = themes
		default:
			return nil, fmt.Errorf("unexpected type for %s", key)
		}
	}
	return out, nil
}

// Only the reviewed Ghostty imports are portable. New themes may contain private paths.
func themes(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var list []struct {
		ID, Name, Appearance string
		CreatedAt            float64
		Source               struct{ GhosttyFile struct{ FileName string } }
		Palette              struct {
			Foreground, Background, Cursor, CursorText, SelectionForeground, SelectionBackground color
			Ansi                                                                                 []color
			PaletteBase, PaletteOverrides                                                        map[int]color
			PaletteGenerate, PaletteHarmonious                                                   bool
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&list); err != nil || list == nil {
		return "", errors.New("unrecognized Rex theme format")
	}
	for _, t := range list {
		if (t.Name != "Imported Theme" && t.Name != "Imported Theme 2") || (t.Source.GhosttyFile.FileName != "catppuccin-latte.conf" && t.Source.GhosttyFile.FileName != "catppuccin-macchiato.conf") {
			return "", errors.New("review custom theme metadata before export")
		}
	}
	return hex.EncodeToString(raw), nil
}

type color struct {
	Red, Green, Blue, Alpha float64
	ColorSpace              string
}

func argument(key string, v any) (string, error) {
	switch kinds[key] {
	case "data":
		return themes(v)
	case "string":
		if s, ok := v.(string); ok && !strings.ContainsAny(s, "\x00\r\n") && !strings.Contains(s, "/Users/") {
			if key == "Workspace.terminalStartupCommand" && s != "" && s != startup {
				return "", errors.New("review terminal startup command before transferring it")
			}
			return s, nil
		}
	case "bool":
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b), nil
		}
	case "int", "float":
		if n, ok := v.(json.Number); ok {
			if kinds[key] == "int" {
				_, err := n.Int64()
				return n.String(), err
			}
			_, err := n.Float64()
			return n.String(), err
		}
	}
	return "", fmt.Errorf("unknown key or invalid type: %s", key)
}

func validate(values settings) error {
	if len(values) == 0 {
		return errors.New("no managed Rex preferences")
	}
	for k, v := range values {
		if _, err := argument(k, v); err != nil {
			return err
		}
	}
	return nil
}

func apply(name string, raw []byte) error {
	var values settings
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&values) != nil {
		return errors.New("invalid Rex settings JSON")
	}
	if err := validate(values); err != nil {
		return err
	}
	current, err := read(name)
	if err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		arg, _ := argument(key, values[key])
		previous, err := argument(key, current[key])
		if err == nil && previous == arg {
			continue
		}
		if err := exec.Command("/usr/bin/defaults", "write", name, key, "-"+kinds[key], arg).Run(); err != nil {
			return fmt.Errorf("write %s: %w", key, err)
		}
	}
	return nil
}

func run(export bool) error {
	if export {
		values, err := read(domain)
		if err != nil {
			return err
		}
		if err := validate(values); err != nil {
			return err
		}
		raw, err := json.MarshalIndent(values, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(file, append(raw, '\n'), 0644)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return apply(domain, raw)
}

func main() {
	export := flag.Bool("export", false, "export managed Rex preferences")
	flag.Parse()
	if err := run(*export); err != nil {
		log.Fatal(err)
	}
}
