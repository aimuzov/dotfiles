package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const guide = "profile.json"

var botSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,95}$`)
var portableLabel = regexp.MustCompile(`^[\p{L}\p{N} ._+#()\-]{1,128}$`)
var portableOption = regexp.MustCompile(`^[a-zA-Z0-9._:#-]{0,128}$`)
var badProfile = errors.New("inconsistent Orca bot or project metadata")

// Never serialize the profile documents or bot.json. Even projectSecretGrants
// and connector identifiers must stay on the original machine.
type botIdentity struct{ ID, Name, Agent, Avatar string }
type botGuide struct {
	Name          string `json:"name"`
	Agent         string `json:"agent"`
	Avatar        string `json:"avatar"`
	Model         string `json:"model,omitempty"`
	Effort        string `json:"effort,omitempty"`
	CodeWork      string `json:"codeWork,omitempty"`
	Questions     string `json:"questions,omitempty"`
	Notifications *struct {
		NeedsPermission bool `json:"needsPermission"`
		TaskComplete    bool `json:"taskComplete"`
		CouldNotFinish  bool `json:"couldNotFinish"`
	} `json:"notifications,omitempty"`
	Project      string   `json:"project,omitempty"`
	Repositories []string `json:"repositories,omitempty"`
}

type localBots map[string][]byte

func discover(home string) (localBots, error) {
	root := filepath.Join(home, "Library/Application Support/Orca")
	if noLinks(filepath.Join(root, "orca-profile-index.json")) != nil || noLinks(filepath.Join(root, "profiles")) != nil {
		return nil, errBotPath
	}
	db, err := profileDB(root, true)
	if err != nil {
		return nil, err
	}
	data, err := sqlite(db, `SELECT domain,payload,content_hash AS hash FROM profile_state_documents
 WHERE domain IN ('bots','projects','repos') AND domain_version=1
 AND (SELECT user_version FROM pragma_user_version)=3
 AND (SELECT value FROM profile_state_meta WHERE key='profile_id')=CAST(X'`+fmt.Sprintf("%x", filepath.Base(filepath.Dir(db)))+`' AS TEXT);`, true)
	if err != nil {
		return nil, err
	}
	var rows []struct{ Domain, Payload, Hash string }
	if json.Unmarshal(data, &rows) != nil {
		return nil, badProfile
	}
	docs := map[string][]byte{}
	for _, row := range rows {
		if digest(row.Payload) != row.Hash {
			return nil, badProfile
		}
		docs[row.Domain] = []byte(row.Payload)
	}
	var bots []struct {
		ID, Folder, HostID, ProjectID string
		botGuide
	}
	var projects []struct {
		ID, DisplayName string
		SourceRepoIDs   []string
	}
	var repos []struct{ ID, Path string }
	if json.Unmarshal(docs["bots"], &bots) != nil || bots == nil {
		return nil, badProfile
	}
	result := localBots{}
	ids := map[string]bool{}
	for _, b := range bots {
		if b.HostID != "local" {
			continue
		}
		if !botSlug.MatchString(b.Folder) || !profileID.MatchString(b.ID) || ids[b.ID] || result[b.Folder] != nil {
			return nil, badProfile
		}
		ids[b.ID] = true
		path := filepath.Join(home, ".orca/bots", b.Folder, "bot.json")
		raw, err := readRegular(path)
		if err != nil {
			return nil, errBotPath
		}
		var m botIdentity
		if json.Unmarshal(raw, &m) != nil || m != (botIdentity{b.ID, b.Name, b.Agent, b.Avatar}) || m.Name == "" || m.Agent == "" {
			return nil, badProfile
		}
		g := b.botGuide
		if !portableLabel.MatchString(g.Name) {
			return nil, badProfile
		}
		for _, option := range []string{g.Avatar, g.Agent, g.Model, g.Effort, g.CodeWork, g.Questions} {
			if !portableOption.MatchString(option) {
				return nil, badProfile
			}
		}
		g.Project = ""
		g.Repositories = nil
		if b.ProjectID != "" {
			if json.Unmarshal(docs["projects"], &projects) != nil || json.Unmarshal(docs["repos"], &repos) != nil {
				return nil, badProfile
			}
			for _, p := range projects {
				if p.ID != b.ProjectID {
					continue
				}
				if g.Project != "" || !portableLabel.MatchString(p.DisplayName) || len(p.SourceRepoIDs) == 0 {
					return nil, badProfile
				}
				g.Project = p.DisplayName
				for _, id := range p.SourceRepoIDs {
					var rel string
					for _, r := range repos {
						if r.ID != id {
							continue
						}
						if rel != "" || id == "" || !filepath.IsAbs(r.Path) {
							return nil, badProfile
						}
						rel, err = filepath.Rel(home, r.Path)
						if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.ContainsAny(rel, ":@\n\r") {
							return nil, badProfile
						}
					}
					if rel == "" {
						return nil, badProfile
					}
					g.Repositories = append(g.Repositories, rel)
				}
				slices.Sort(g.Repositories)
			}
			if g.Project == "" {
				return nil, badProfile
			}
		}
		out, err := json.MarshalIndent(g, "", "  ")
		if err != nil || confidential.Match(out) {
			return nil, badProfile
		}
		result[b.Folder] = append(out, '\n')
	}
	return result, nil
}

func (bots localBots) snapshot(live, rel string) ([]byte, os.FileMode, error) {
	folder, tail, _ := strings.Cut(rel, "/")
	if bots[folder] == nil {
		return nil, 0, errBotPath
	}
	if tail == guide {
		return bots[folder], 0600, nil
	}
	path := filepath.Join(live, rel)
	data, err := readRegular(path)
	if err != nil {
		return nil, 0, err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	return data, st.Mode().Perm(), nil
}
