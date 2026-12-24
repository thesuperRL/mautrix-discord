// mautrix-discord - A Matrix-Discord puppeting bridge.
// Copyright (C) 2022 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bwmarrin/discordgo"
	"go.mau.fi/util/configupgrade"
	"gopkg.in/yaml.v3"
	"maunium.net/go/maulogger/v2"
	"maunium.net/go/mautrix/id"

	"go.mau.fi/mautrix-discord/config"
	"go.mau.fi/mautrix-discord/database"
)

func newTestUser(mxid id.UserID, discordID string, loggedIn bool) *User {
	dbUser := &database.User{MXID: mxid, DiscordID: discordID}
	if loggedIn {
		dbUser.DiscordToken = "token"
	}
	return &User{
		User:    dbUser,
		Session: &discordgo.Session{},
	}
}

func newTestBridge(defaultRelays []string, users ...*User) *DiscordBridge {
	br := &DiscordBridge{
		Config:      &config.Config{},
		usersByMXID: map[id.UserID]*User{},
	}
	br.Log = maulogger.Create()
	br.Config.Bridge.Relay.DefaultRelays = defaultRelays
	for _, u := range users {
		br.usersByMXID[u.MXID] = u
	}
	return br
}

func TestGetLoggedInUserForPortal_PrefersConfiguredMXIDRelay(t *testing.T) {
	relay := newTestUser("@reconciler:example.com", "1", true)
	other := newTestUser("@someone:example.com", "2", true)
	br := newTestBridge([]string{"@reconciler:example.com"}, relay, other)

	got := br.getLoggedInUserForPortal()
	if got != relay {
		t.Fatalf("expected configured relay user to be picked, got %v", got)
	}
}

func TestGetLoggedInUserForPortal_PrefersConfiguredDiscordIDRelay(t *testing.T) {
	relay := newTestUser("@reconciler:example.com", "123456789", true)
	other := newTestUser("@someone:example.com", "2", true)
	br := newTestBridge([]string{"123456789"}, relay, other)

	got := br.getLoggedInUserForPortal()
	if got != relay {
		t.Fatalf("expected configured relay user to be picked by DiscordID, got %v", got)
	}
}

func TestGetLoggedInUserForPortal_FallsBackWhenRelayNotLoggedIn(t *testing.T) {
	relay := newTestUser("@reconciler:example.com", "1", false)
	other := newTestUser("@someone:example.com", "2", true)
	br := newTestBridge([]string{"@reconciler:example.com"}, relay, other)

	got := br.getLoggedInUserForPortal()
	if got != other {
		t.Fatalf("expected fallback to logged-in user, got %v", got)
	}
}

func TestGetLoggedInUserForPortal_NoRelayConfigured(t *testing.T) {
	other := newTestUser("@someone:example.com", "2", true)
	br := newTestBridge(nil, other)

	got := br.getLoggedInUserForPortal()
	if got != other {
		t.Fatalf("expected the only logged-in user to be picked, got %v", got)
	}
}

func TestGetLoggedInUserForPortal_NoneLoggedIn(t *testing.T) {
	other := newTestUser("@someone:example.com", "2", false)
	br := newTestBridge(nil, other)

	if got := br.getLoggedInUserForPortal(); got != nil {
		t.Fatalf("expected nil when nobody is logged in, got %v", got)
	}
}

// The upgrader rebuilds the config from example-config.yaml and keeps only keys
// it copies explicitly, so an uncopied default_relays silently loads as empty.
func TestConfigUpgradeKeepsDefaultRelays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	err := os.WriteFile(path, []byte("bridge:\n    relay:\n        default_relays: [\"@reconciler:example.com\"]\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := configupgrade.Do(path, false, &configupgrade.StructUpgrader{
		SimpleUpgrader: configupgrade.SimpleUpgrader(config.DoUpgrade),
		Blocks:         config.SpacedBlocks,
		Base:           ExampleConfig,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Bridge struct {
			Relay struct {
				DefaultRelays []string `yaml:"default_relays"`
			} `yaml:"relay"`
		} `yaml:"bridge"`
	}
	if err = yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if relays := got.Bridge.Relay.DefaultRelays; len(relays) != 1 || relays[0] != "@reconciler:example.com" {
		t.Fatalf("default_relays lost in config upgrade: %v", relays)
	}
}

func TestThreadCreationSession_OnlyUsesConfiguredBot(t *testing.T) {
	const relayMXID = "@reconciler:example.com"
	readySession := func(token string, isBot bool) *discordgo.Session {
		state := discordgo.NewState()
		state.User = &discordgo.User{ID: "1", Bot: isBot}
		return &discordgo.Session{Token: token, IsUser: !isBot, DataReady: true, State: state}
	}
	relay := newTestUser(relayMXID, "1", true)
	person := newTestUser("@person:example.com", "2", true)
	person.Session = readySession("person", false)
	br := newTestBridge([]string{relayMXID}, relay, person)

	relay.Session = readySession("Bot token", true)
	if got := br.threadCreationSession(); got != relay.Session {
		t.Fatalf("expected the configured bot session, got %v", got)
	}
	relay.Session = readySession("user-token", false)
	if got := br.threadCreationSession(); got != nil {
		t.Fatal("a personal account configured as relay must not create threads")
	}
	relay.Session = nil
	if got := br.threadCreationSession(); got != nil {
		t.Fatal("must not fall back to another logged-in user")
	}
}
