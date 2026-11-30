package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

var loginPattern = regexp.MustCompile("^[A-Za-z0-9]+(?:-[A-Za-z0-9]+)*$")

func ValidLogin(login string) bool {
	return len(login) <= 39 && loginPattern.MatchString(login)
}

type Account struct {
	Username string `yaml:"username"`
	ID       string `yaml:"id,omitempty"`
	Label    string `yaml:"label"`
	Type     string `yaml:"type"`
	Status   string `yaml:"status"`
}

type Config struct {
	Accounts []Account `yaml:"accounts"`
	Settings struct {
		RefreshWindowDays *int `yaml:"refresh_window_days,omitempty"`
	} `yaml:"settings,omitempty"`
}

func (c Config) RefreshWindowDays() int {
	if c.Settings.RefreshWindowDays == nil {
		return 30
	}
	return *c.Settings.RefreshWindowDays
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return parse(data)
}

func parse(data []byte) (Config, error) {
	var c Config
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&c); err != nil {
		return c, fmt.Errorf("accounts.yaml: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return c, errors.New("accounts.yaml must contain one YAML document")
	}
	if len(c.Accounts) == 0 || c.RefreshWindowDays() < 1 || c.RefreshWindowDays() > 366 {
		return c, errors.New("configure at least one account and a refresh window of 1 to 366 days")
	}
	logins, ids := map[string]bool{}, map[string]bool{}
	for _, a := range c.Accounts {
		login := strings.ToLower(a.Username)
		if !ValidLogin(a.Username) || strings.TrimSpace(a.Label) == "" || strings.IndexFunc(a.Label, unicode.IsControl) >= 0 ||
			(a.Type != "personal" && a.Type != "professional") ||
			(a.Status != "active" && a.Status != "archived") {
			return c, fmt.Errorf("invalid account configuration for %q", a.Username)
		}
		if logins[login] || (a.ID != "" && ids[a.ID]) {
			return c, fmt.Errorf("duplicate account username or ID for %s", a.Username)
		}
		logins[login], ids[a.ID] = true, true
	}
	return c, nil
}

// Archive changes just the status node in the YAML document. Other fields and comments are retained.
func Archive(data []byte, username string) ([]byte, error) {
	c, err := parse(data)
	if err != nil {
		return nil, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	var accounts *yaml.Node
	root := document.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "accounts" {
			accounts = root.Content[i+1]
		}
	}
	for i, a := range c.Accounts {
		if !strings.EqualFold(a.Username, username) {
			continue
		}
		if a.Status == "archived" {
			return data, nil
		}
		if accounts == nil || accounts.Kind != yaml.SequenceNode || len(accounts.Content) <= i {
			return nil, errors.New("edit status directly when accounts are defined through YAML aliases")
		}
		account := accounts.Content[i]
		for j := 0; j < len(account.Content); j += 2 {
			if account.Content[j].Value == "status" {
				account.Content[j+1].Kind = yaml.ScalarNode
				account.Content[j+1].Tag = "!!str"
				account.Content[j+1].Alias = nil
				account.Content[j+1].Value = "archived"
				var output bytes.Buffer
				encoder := yaml.NewEncoder(&output)
				encoder.SetIndent(2)
				if err := encoder.Encode(&document); err != nil {
					return nil, err
				}
				return output.Bytes(), encoder.Close()
			}
		}
		return nil, errors.New("edit status directly when the account status is inherited through a YAML alias")
	}
	return nil, fmt.Errorf("unknown account %q", username)
}
