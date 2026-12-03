//go:build js && wasm

package main

import (
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall/js"
	"time"
)

//go:embed web/*.json
var content embed.FS

func init() {
	browserMain = runBrowserGame
}

func runBrowserGame() {
	worlds, err := loadArenas()
	if err != nil {
		js.Global().Set("yardGameError", err.Error())
		return
	}
	profiles := &profileStore{
		entries: make(map[string]profileEntry), supplied: true,
		load: func(token string) (raidFunds, bool, error) {
			data := js.Global().Call("yardReadStash", token).String()
			if data == "" {
				return raidFunds{}, false, nil
			}
			var funds raidFunds
			err := json.Unmarshal([]byte(data), &funds)
			return funds, true, err
		},
		save: func(token string, funds raidFunds) error {
			data, err := json.Marshal(funds)
			if err != nil {
				return err
			}
			if !js.Global().Call("yardWriteStash", token, string(data)).Bool() {
				return errors.New("browser stash storage is full or unavailable")
			}
			return nil
		},
	}
	host, err := newBrowserHost(worlds, profiles, "")
	if err != nil {
		js.Global().Set("yardGameError", err.Error())
		return
	}
	handle := js.FuncOf(func(_ js.Value, args []js.Value) any {
		r := httptest.NewRequest(http.MethodPost, "/_yard/"+args[0].String(), strings.NewReader(args[1].String()))
		w := httptest.NewRecorder()
		host.api(w, r)
		return map[string]any{"status": w.Code, "body": w.Body.String()}
	})
	js.Global().Set("yardGameRequest", handle)
	ticker := time.NewTicker(time.Second / 60)
	defer ticker.Stop()
	for now := range ticker.C {
		host.tick(now)
	}
}
