// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// WoWSims' own page, without a browser. Which request a character becomes - buffs, options, the rotation that goes with the talents - is decided by the code of
// their page, and different for each class. So that code itself runs here: sims-page/ makes one file of it for each version of WoWSims, which this repository's
// Actions put on its "wowsims" branch. It gets no files, no network and no clock: only what is handed to it.

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const (
	simsPackKind = 1 // of the file, and of what the code in it is asked
	simsPackFile = "page.json.gz"
)

type simsPack struct {
	Kind  int             `json:"kind"`
	Tag   string          `json:"tag"`
	Code  string          `json:"code"`
	Lists json.RawMessage `json:"lists"`
	lists obj
	prog  *goja.Program
}

func readPack(b []byte, tag string) (*simsPack, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("WoWSims' page couldn't be read")
	}
	p := &simsPack{}
	if b, err = io.ReadAll(io.LimitReader(z, 60<<20)); err != nil || json.Unmarshal(b, p) != nil || json.Unmarshal(p.Lists, &p.lists) != nil {
		return nil, errors.New("WoWSims' page couldn't be read")
	}
	if p.Kind != simsPackKind {
		return nil, errors.New("WoWSims' page is made for another version of the dock")
	}
	if p.Tag != tag || p.Code == "" || len(arr(p.lists, "specs")) == 0 || len(arr(p.lists, "classes")) == 0 {
		return nil, errors.New("WoWSims' page isn't complete")
	}
	return p, nil
}
func openPack(dir, tag string) (*simsPack, error) {
	b, err := os.ReadFile(filepath.Join(dir, simsPackFile))
	if err != nil {
		return nil, errors.New("WoWSims' page isn't there")
	}
	return readPack(b, tag)
}
func (p *simsPack) spec(key string) obj {
	for _, s := range arr(p.lists, "specs") {
		if str(s, "key") == key {
			return s.(obj)
		}
	}
	return nil
}

type simsPage struct{ vm *goja.Runtime }

// the page knows only the items it is told: reading all of them would take it seconds
func (v *simsVersion) page(items map[int]bool) (*simsPage, error) {
	p := v.pack
	if p.prog == nil {
		c, err := goja.Compile("wowsims.js", p.Code, false)
		if err != nil {
			return nil, errors.New("WoWSims' page doesn't run here")
		}
		p.prog = c
	}
	db := obj{}
	for k, x := range v.db.raw {
		switch k {
		case "items":
			l := list{}
			for n := range items {
				if i := v.db.items[n]; i != nil {
					l = append(l, i)
				}
			}
			for _, n := range arr(p.lists, "carried") {
				if f, _ := n.(float64); !items[int(f)] && v.db.items[int(f)] != nil {
					l = append(l, v.db.items[int(f)])
				}
			}
			db[k] = l
		case "spellIcons", "itemIcons", "npcs", "factions":
			db[k] = list{}
		default:
			db[k] = x
		}
	}
	text, err := json.Marshal(db)
	if err != nil {
		return nil, err
	}
	g := &simsPage{goja.New()}
	g.vm.SetMaxCallStackSize(4000)
	if _, err = g.in(func() (goja.Value, error) { return g.vm.RunProgram(p.prog) }); err != nil {
		return nil, err
	}
	file, ok := goja.AssertFunction(g.vm.Get("brainFile"))
	if !ok {
		return nil, errors.New("WoWSims' page doesn't run here")
	}
	for name, t := range map[string]string{"db.json": string(text), "item_first_seen.json": "[]"} {
		if _, err = file(goja.Undefined(), g.vm.ToValue(name), g.vm.ToValue(t)); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func (g *simsPage) in(do func() (goja.Value, error)) (v goja.Value, err error) {
	stop := time.AfterFunc(90*time.Second, func() { g.vm.Interrupt("too long") })
	defer stop.Stop()
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("WoWSims' page stopped")
		}
	}()
	if v, err = do(); err != nil {
		var late *goja.InterruptedError
		if errors.As(err, &late) {
			return nil, errors.New("WoWSims' page needed too long")
		}
		return nil, pageError(err.Error())
	}
	return v, nil
}
func pageError(s string) error {
	s, _, _ = strings.Cut(s, "\n")
	s = strings.TrimPrefix(s, "Error: ")
	if len(s) > 200 {
		s = s[:200]
	}
	return errors.New(s)
}

// calls one of its functions. They all promise a text of JSON
func (g *simsPage) call(name string, to any, with ...any) error {
	o := g.vm.Get("brain")
	if o == nil {
		return errors.New("WoWSims' page doesn't run here")
	}
	f, ok := goja.AssertFunction(o.ToObject(g.vm).Get(name))
	if !ok {
		return fmt.Errorf("WoWSims' page has no %s", name)
	}
	var in []goja.Value
	for _, x := range with {
		in = append(in, g.vm.ToValue(x))
	}
	v, err := g.in(func() (goja.Value, error) { return f(goja.Undefined(), in...) })
	if err != nil {
		return err
	}
	p, ok := v.Export().(*goja.Promise)
	if !ok || p.State() == goja.PromiseStatePending {
		return errors.New("WoWSims' page didn't answer")
	}
	if p.State() == goja.PromiseStateRejected {
		return pageError(p.Result().String())
	}
	if json.Unmarshal([]byte(p.Result().String()), to) != nil {
		return errors.New("WoWSims' page answered something else")
	}
	return nil
}

// the phone's wish, as their page would put it. Also what had to be left out, and the page, which is asked for the stats afterwards
func (v *simsVersion) job(in obj, seed int64) (req obj, left []string, g *simsPage, err error) {
	key := str(in, "spec")
	if key == "" {
		return nil, nil, nil, errors.New("update the Sims addon: this one is too old for the dock")
	}
	if v.pack.spec(key) == nil {
		return nil, nil, nil, errors.New("WoWSims doesn't simulate this kind of character")
	}
	if !talentText.MatchString(str(in, "talents")) {
		return nil, nil, nil, errors.New("the talents couldn't be read")
	}
	want := map[int]bool{}
	for _, k := range []string{"gear", "swap"} {
		for _, x := range arr(in, k) {
			if n := int(num(x, "id")); n > 0 {
				want[n] = true
			}
		}
	}
	if g, err = v.page(want); err != nil {
		return nil, nil, nil, err
	}
	text, err := json.Marshal(in)
	if err != nil {
		return nil, nil, nil, err
	}
	var out struct {
		Left    []string
		Request obj
	}
	if err = g.call("request", &out, key, string(text), fmt.Sprint(seed)); err != nil {
		return nil, nil, nil, err
	}
	if out.Request == nil {
		return nil, nil, nil, errors.New("WoWSims' page sent nothing")
	}
	return out.Request, out.Left, g, nil
}

// one of a spec's own setups as a wish: what it starts with, or with a build on top
func (v *simsVersion) own(spec obj, build int, fights float64) obj {
	w := copyOf(dig(spec, "defaults").(obj))
	if b, _ := nth(arr(spec, "builds"), build).(obj); build >= 0 && b != nil {
		for k, x := range b {
			if k != "name" && k != "group" {
				w[k] = x
			}
		}
	}
	gear := list{}
	for _, x := range arr(w, "gear") {
		if g, _ := x.(obj); g != nil {
			gear = append(gear, obj{"id": g["id"], "enchant": g["e"], "suffix": g["s"]})
		} else {
			gear = append(gear, obj{})
		}
	}
	w["gear"], w["spec"], w["fights"] = gear, spec["key"], fights
	return w
}
