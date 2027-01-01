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
	"path/filepath"
	"reflect"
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
	raw, err := defaults("export", name, "-")
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return decode(raw)
}

func decode(raw []byte) (settings, error) {
	var root struct {
		XMLName xml.Name `xml:"plist"`
		Dict    *struct {
			Entries []struct {
				XMLName xml.Name
				Text    string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	if root.Dict == nil {
		return nil, errors.New("missing plist dictionary")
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
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("duplicate preference %s", key)
		}
		typeName := map[string]string{"string": "string", "integer": "int", "real": "float", "data": "data", "true": "bool", "false": "bool"}[v.XMLName.Local]
		if typeName != kinds[key] {
			return nil, fmt.Errorf("unexpected plist type for %s", key)
		}
		switch v.XMLName.Local {
		case "string":
			out[key] = v.Text
		case "true", "false":
			out[key] = v.XMLName.Local == "true"
		case "real", "integer":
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
			if _, ok := themes.([]any); !ok {
				return nil, errors.New("expected a list of Rex themes")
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
	return applyWith(name, raw, defaults)
}

func defaults(args ...string) ([]byte, error) {
	return exec.Command("/usr/bin/defaults", args...).Output()
}

func backup(raw []byte) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Library/Application Support/com.superlogical.rex/chezmoi-backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("expected private Rex backup directory")
	}
	f, err := os.CreateTemp(dir, "preferences-*.plist")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

type change struct {
	key, next string
	previous  *string
}

type defaultsCommand func(...string) ([]byte, error)

func applyWith(name string, raw []byte, command defaultsCommand) error {
	var values settings
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&values) != nil {
		return errors.New("invalid Rex settings JSON")
	}
	if err := validate(values); err != nil {
		return err
	}
	before, err := command("export", name, "-")
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	current, err := decode(before)
	if err != nil {
		return err
	}

	// Theme IDs refer to entries in the same list. Keep the local set together.
	if local, ok := current["Workspace.customThemes"].([]any); ok && len(local) > 0 {
		for _, key := range []string{"Workspace.customThemes", "Workspace.darkThemeID", "Workspace.lightThemeID"} {
			delete(values, key)
		}
	}
	if _, ok := current["Workspace.terminalStartupCommand"]; ok {
		delete(values, "Workspace.terminalStartupCommand")
	}

	var changes []change
	for _, key := range slices.Sorted(maps.Keys(values)) {
		arg, err := argument(key, values[key])
		if err != nil {
			return err
		}
		item := change{key: key, next: arg}
		if old, ok := current[key]; ok {
			previous, err := argument(key, old)
			if err != nil {
				return err
			}
			item.previous = &previous
			if previous == arg {
				continue
			}
		}
		changes = append(changes, item)
	}
	if len(changes) == 0 {
		return nil
	}
	path, err := backup(before)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Rex: saved preferences to", path)
	for i, item := range changes {
		key := item.key
		if _, err := command("write", name, key, "-"+kinds[key], item.next); err != nil {
			if restoreErr := rollback(command, name, changes[:i+1], current, values); restoreErr != nil {
				return fmt.Errorf("write %s: %w; restore failed: %w; backup: %s", key, err, restoreErr, path)
			}
			return fmt.Errorf("write %s: %w; restored previous preferences", key, err)
		}
	}
	return nil
}

// defaults import merges dictionaries, so it cannot undo newly created keys.
func rollback(command defaultsCommand, name string, changes []change, before, wanted settings) error {
	raw, err := command("export", name, "-")
	if err != nil {
		return err
	}
	now, err := decode(raw)
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range slices.Backward(changes) {
		key := item.key
		if reflect.DeepEqual(now[key], before[key]) {
			continue
		}
		if !reflect.DeepEqual(now[key], wanted[key]) {
			failures = append(failures, fmt.Errorf("%s changed during apply", key))
			continue
		}
		if item.previous != nil {
			_, err = command("write", name, key, "-"+kinds[key], *item.previous)
		} else {
			_, err = command("delete", name, key)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", key, err))
		}
	}
	return errors.Join(failures...)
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
