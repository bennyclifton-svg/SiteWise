package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// profile.add_room adds one line to the accommodation schedule the way the
// screen does: an insert at the end, then each field the PM gave. The
// schedule's lines are covered by Undo, so the whole thing is one change.

type roomLines struct {
	Lines []struct {
		ID    string `json:"id"`
		Space string `json:"space"`
		Name  struct {
			Value string `json:"value"`
		} `json:"name"`
		Level   roomCell `json:"level"`
		Area    roomCell `json:"area"`
		Comment struct {
			Value string `json:"value"`
		} `json:"comment"`
	} `json:"lines"`
}

type roomCell struct {
	Value string `json:"value"`
	Band  string `json:"band"`
}

// shown is the cell as a read prints it: a dash when blank, and an
// estimate named as one so nobody takes it for a document's or the PM's.
func (c roomCell) shown() string {
	if c.Value != "" && c.Band == "estimate" {
		return c.Value + " (estimate)"
	}
	return orDash(c.Value)
}

func accommodationLines(ctx context.Context, d Deps, project string) (roomLines, error) {
	var out struct {
		Accommodation roomLines `json:"accommodation"`
	}
	status, body, err := callRoute(ctx, d, project, "GET /projects/{id}/profile", sent{})
	if err != nil {
		return roomLines{}, err
	}
	if status != 200 {
		return roomLines{}, routeRefusal(status, body)
	}
	return out.Accommodation, json.Unmarshal(body, &out)
}

func roomOperations() []operation {
	return []operation{fillRoomsOperation(), {
		Name: "profile.add_room", About: "Add a space to the accommodation schedule.",
		Fields:    `name; level (optional, in words as a drawing names it: "Level 1", "Ground", never a bare number); area (square metres, optional); comment (optional); estimate (true when the level and area are your estimate, which the PM asked for)`,
		Figures:   map[string]string{"area": "number"},
		Estimates: []string{"area"},
		Run: func(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
			var f struct {
				Name    string `json:"name"`
				Level   string `json:"level"`
				Area    any    `json:"area"`
				Comment string `json:"comment"`
				// Estimate marks the level and area as an estimate to check.
				Estimate bool `json:"estimate"`
			}
			if err := decodeFields(raw, &f); err != nil {
				return "", err
			}
			if strings.TrimSpace(f.Name) == "" {
				return "", refuse("name", "A space needs a name.")
			}
			before, err := accommodationLines(ctx, d, project)
			if err != nil {
				return "", err
			}
			had := map[string]bool{}
			order := []string{}
			for _, l := range before.Lines {
				had[l.ID] = true
				order = append(order, l.ID)
			}
			post := func(body map[string]any) (roomLines, error) {
				var after roomLines
				status, resp, err := callRoute(ctx, d, project, "POST /projects/{id}/profile/accommodation", sent{Body: body})
				if err != nil {
					return after, err
				}
				if status < 200 || status > 299 {
					return after, routeRefusal(status, resp)
				}
				// The handler answers with the table, or with the profile holding it.
				var wrapped struct {
					Accommodation *roomLines `json:"accommodation"`
				}
				if json.Unmarshal(resp, &wrapped) == nil && wrapped.Accommodation != nil {
					return *wrapped.Accommodation, nil
				}
				return after, json.Unmarshal(resp, &after)
			}
			after, err := post(map[string]any{"op": "insert", "order": append(order, "new:0")})
			if err != nil {
				return "", err
			}
			id := ""
			for _, l := range after.Lines {
				if !had[l.ID] {
					id = l.ID
				}
			}
			if id == "" {
				return "", refuse("", "The new line could not be found after it was added.")
			}
			area := ""
			if f.Area != nil {
				area = strings.TrimSpace(fmt.Sprint(f.Area))
			}
			for _, set := range [][2]string{{"name", strings.TrimSpace(f.Name)}, {"level", strings.TrimSpace(f.Level)}, {"area", area}, {"comment", strings.TrimSpace(f.Comment)}} {
				if set[1] == "" {
					continue
				}
				estimate := f.Estimate && (set[0] == "level" || set[0] == "area")
				if _, err := post(map[string]any{"op": "set", "lines": []string{id}, "field": set[0], "value": set[1], "estimate": estimate}); err != nil {
					return "", err
				}
			}
			said := fmt.Sprintf("Added %q to the accommodation schedule", strings.TrimSpace(f.Name))
			if f.Level != "" {
				said += ", " + strings.TrimSpace(f.Level)
			}
			if area != "" {
				said += ", " + area + " m²"
			}
			if f.Estimate && (area != "" || f.Level != "") {
				said += ", as an estimate to check"
			}
			return said + ".", nil
		},
	}}
}

// profile.fill_rooms fills levels and areas on many lines in one short
// operation. A schedule filled one edit at a time was cut off at the reply
// cap in the live run of 29 November 2026; this is one call, one change
// and one line on the card.
func fillRoomsOperation() operation {
	return operation{Name: "profile.fill_rooms", About: "Fill levels and areas on many spaces of the accommodation schedule in one go; a named space that is not there is added.",
		Fields:    `rooms (a list, at most 80; each has line (an id from read accommodation) or name (a new space), and level (in words: "Level 1", "Ground", never a bare number) and area (square metres), both optional); estimate (true when the levels and areas are your estimate, which the PM asked for: then only blank cells are filled)`,
		Figures:   map[string]string{"rooms.area": "number"},
		Estimates: []string{"rooms.area"},
		Run:       fillRooms}
}

// postRooms sends one edit to the schedule's own route and returns the table.
func postRooms(ctx context.Context, d Deps, project string, body map[string]any) (roomLines, error) {
	var after roomLines
	status, resp, err := callRoute(ctx, d, project, "POST /projects/{id}/profile/accommodation", sent{Body: body})
	if err != nil {
		return after, err
	}
	if status < 200 || status > 299 {
		return after, routeRefusal(status, resp)
	}
	return after, json.Unmarshal(resp, &after)
}

func fillRooms(ctx context.Context, d Deps, who opActor, project string, raw json.RawMessage) (string, error) {
	var f struct {
		Rooms []struct {
			Line  string `json:"line"`
			Name  string `json:"name"`
			Level string `json:"level"`
			Area  any    `json:"area"`
		} `json:"rooms"`
		Estimate bool `json:"estimate"`
	}
	if err := decodeFields(raw, &f); err != nil {
		return "", err
	}
	if len(f.Rooms) == 0 || len(f.Rooms) > 80 {
		return "", refuse("rooms", "Name between 1 and 80 spaces.")
	}
	table, err := accommodationLines(ctx, d, project)
	if err != nil {
		return "", err
	}
	type cells struct{ level, area roomCell }
	have := map[string]cells{}
	var order []string
	for _, l := range table.Lines {
		have[l.ID] = cells{l.Level, l.Area}
		order = append(order, l.ID)
	}
	// Lines that take the same value are set together: one write each.
	type value struct{ field, value string }
	sets := map[value][]string{}
	var keys []value
	filled, left, added := 0, 0, 0
	for i, r := range f.Rooms {
		id, name := strings.TrimSpace(r.Line), strings.TrimSpace(r.Name)
		area := ""
		switch a := r.Area.(type) {
		case nil:
		case float64:
			area = strconv.FormatFloat(a, 'f', -1, 64)
		default:
			area = strings.TrimSpace(fmt.Sprint(a))
		}
		var has cells
		switch {
		case id != "":
			c, ok := have[id]
			if !ok {
				return "", refuse("rooms", "There is no line %q in the schedule. Use an id from read accommodation, or name for a new space.", id)
			}
			has = c
		case name != "":
			after, err := postRooms(ctx, d, project, map[string]any{"op": "insert", "order": append(slices.Clone(order), "new:0"), "value": name})
			if err != nil {
				return "", err
			}
			for _, l := range after.Lines {
				if _, old := have[l.ID]; !old {
					id = l.ID
				}
			}
			if id == "" {
				return "", refuse("", "The new line could not be found after it was added.")
			}
			have[id], order = cells{}, append(order, id)
			added++
		default:
			return "", refuse("rooms", "Space %d needs a line id or a name.", i+1)
		}
		touched := name != "" && r.Line == ""
		for _, c := range []struct {
			field, value string
			has          roomCell
		}{{"level", strings.TrimSpace(r.Level), has.level}, {"area", area, has.area}} {
			switch {
			case c.value == "":
				continue
			case f.Estimate && c.has.Value != "" && c.has.Band != "estimate":
				left++ // an estimate fills blanks only
				continue
			}
			k := value{c.field, c.value}
			if _, seen := sets[k]; !seen {
				keys = append(keys, k)
			}
			sets[k], touched = append(sets[k], id), true
		}
		if touched {
			filled++
		}
	}
	if filled == 0 {
		return "", refuse("rooms", "Every level and area named is already filled; an estimate fills blanks only.")
	}
	for _, k := range keys {
		if _, err := postRooms(ctx, d, project, map[string]any{"op": "set", "lines": sets[k], "field": k.field, "value": k.value, "estimate": f.Estimate}); err != nil {
			return "", err
		}
	}
	said := "Filled " + countOf(filled, "space") + " of the accommodation schedule"
	if added > 0 {
		said += fmt.Sprintf(" (%d new)", added)
	}
	if f.Estimate {
		said += ", as estimates to check"
	}
	if left > 0 {
		said += fmt.Sprintf("; left %d that already had a value", left)
	}
	return said + ".", nil
}

// readAccommodation renders the schedule's lines with their ids.
func chatAccommodation(ctx context.Context, d Deps, project string, r *reader) error {
	t, err := accommodationLines(ctx, d, project)
	if err != nil {
		return err
	}
	if len(t.Lines) == 0 {
		r.line("Accommodation schedule: no lines.")
		return nil
	}
	r.line("Accommodation schedule (id | space | level | area m² | comment). A dash is blank.")
	for _, l := range t.Lines {
		if l.Level.Band == "estimate" || l.Area.Band == "estimate" {
			// Said only when there is one, so a schedule without estimates
			// never carries the word.
			r.line("A value marked (estimate) is chat's own estimate, to check until the PM edits or confirms it.")
			break
		}
	}
	for _, l := range t.Lines {
		name := l.Name.Value
		if name == "" {
			name = l.Space
		}
		// A line's id may be a catalogue key, so it is given whole.
		id := ""
		if !r.plain {
			id = l.ID + " "
		}
		r.line("  %s%s | %s | %s | %s", id, name, l.Level.shown(), l.Area.shown(), orDash(l.Comment.Value))
	}
	return nil
}
