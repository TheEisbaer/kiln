package web

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/TheEisbaer/kiln/internal/store"
)

// uiFixtures are the page's fixtures in testdata/ui, which go run ./check ui
// serves, and the number of card answers each has.
var uiFixtures = map[string]int{"normal": 1, "worst": 1, "empty": 0, "flight": 1}

// decodeStrict decodes a fixture's file into v with no unknown field, and
// fails unless v encodes back to the same JSON value: a field the file lacks
// is written by the encoder and so differs.
func decodeStrict(t *testing.T, file string, v any) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if dec.More() {
		t.Fatalf("%s: more than one JSON value", file)
	}
	again, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Errorf("%s does not encode back to itself: it lacks a field, or holds one in another form\nencoded: %s", file, again)
	}
}

// uiPart is a cost's part as the store has it.
func uiPart(p partJSON) store.Part { return store.Part{USD: p.USD, Runs: p.Runs, Unknown: p.Unknown} }

// uiDerived checks the fields of a tile that web.go derives.
func uiDerived(t *testing.T, where string, c tileJSON) {
	t.Helper()
	if want := headline(c.Title); c.Headline != want {
		t.Errorf("%s: card %d's headline is %q, want %q", where, c.ID, c.Headline, want)
	}
	if c.Cost == nil {
		return
	}
	cost := store.CardCost{Total: uiPart(c.Cost.Total), Spec: uiPart(c.Cost.Spec), Implement: uiPart(c.Cost.Implement), Review: uiPart(c.Cost.Review)}
	if want := costText(cost.Total); c.Cost.Text != want {
		t.Errorf("%s: card %d's cost text is %q, want %q", where, c.ID, c.Cost.Text, want)
	}
	if want := costLabel(cost); c.Cost.Label != want {
		t.Errorf("%s: card %d's cost label is %q, want %q", where, c.ID, c.Cost.Label, want)
	}
}

func TestUIFixtures(t *testing.T) {
	for name, answers := range uiFixtures {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("testdata", "ui", name)
			var b boardJSON
			decodeStrict(t, filepath.Join(dir, "board.json"), &b)
			tiles := map[int64]tileJSON{}
			for _, c := range b.Cards {
				uiDerived(t, "board.json", c)
				tiles[c.ID] = c
			}
			for _, p := range b.Proposals {
				if want := headline(p.Title); p.Headline != want {
					t.Errorf("proposal %d's headline is %q, want %q", p.ID, p.Headline, want)
				}
				if want := tiles[p.Card].Headline; p.CardHeadline != want {
					t.Errorf("proposal %d's card headline is %q, want %q", p.ID, p.CardHeadline, want)
				}
			}
			var since time.Time
			if b.Pause.Since != nil {
				since = *b.Pause.Since
			}
			if want := pauseOf(store.Pauses{Rule: b.Paused, Developer: since}); !reflect.DeepEqual(b.Pause, want) {
				t.Errorf("the pause is %+v, want %+v", b.Pause, want)
			}
			m := b.Measures
			want := measures(store.Measures{Merged: m.Merged, Interventions: m.Interventions, Dropped: m.Dropped, NeededFix: m.NeededFix},
				store.ProposalCounts{Made: m.Proposals.Made, Accepted: m.Proposals.Accepted, Dismissed: m.Proposals.Dismissed})
			if !reflect.DeepEqual(m, want) {
				t.Errorf("the measures are %+v, want %+v", m, want)
			}

			files, err := filepath.Glob(filepath.Join(dir, "cards", "*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != answers {
				t.Errorf("%d card answers, want %d: %v", len(files), answers, files)
			}
			for _, file := range files {
				var c cardJSON
				decodeStrict(t, file, &c)
				if got, want := filepath.Base(file), strconv.FormatInt(c.ID, 10)+".json"; got != want {
					t.Errorf("%s holds card %d, so its name is %s", file, c.ID, want)
				}
				uiDerived(t, file, c.tileJSON)
				tile, ok := tiles[c.ID]
				if !ok {
					t.Errorf("%s: card %d is not on the board", file, c.ID)
				}
				// The card's documents are its own; the tile's kinds are
				// shadowed in its JSON.
				own := c.tileJSON
				own.Documents, tile.Documents = nil, nil
				if !reflect.DeepEqual(own, tile) {
					t.Errorf("%s: the card's tile part differs from its tile on the board\ncard: %+v\nboard: %+v", file, own, tile)
				}
				if !c.Now.Equal(b.Now) {
					t.Errorf("%s: now is %v, the board's %v", file, c.Now, b.Now)
				}
			}
		})
	}
}
