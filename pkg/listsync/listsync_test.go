package listsync

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
)

type item struct {
	ID    string `json:"id"`
	Value int    `json:"value"`
}

func TestDiff(t *testing.T) {
	var h History
	a, b, c, d := item{"a", 1}, item{"b", 2}, item{"c", 3}, item{"d", 4}
	one, err := Diff(&h, "", []item{a, b, c, d})
	if err != nil || one.Base != "" || len(one.Items) != 4 {
		t.Fatal(one, err)
	}
	if unchanged, err := Diff(&h, one.Cursor, []item{a, b, c, d}); err != nil || unchanged != nil {
		t.Fatal(unchanged, err)
	}
	for _, tc := range []struct {
		rows []item
		want string
	}{
		{[]item{d, b, c}, "[[3,1],[1,2]]"},
		{[]item{a, item{"b", 8}, c, d}, `[[0,1],{"id":"b","value":8},[2,2]]`},
		{[]item{a, b, c, d, a}, "[[0,4],[0,1]]"},
		{[]item{}, "[]"},
	} {
		u, err := Diff(&h, one.Cursor, tc.rows)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(u.Items)
		if err != nil || string(b) != tc.want || (len(tc.rows) > 0 && u.Base != one.Cursor) {
			t.Fatal(string(b), u, err)
		}
	}
	for i := range 20 {
		_, _ = Diff(&h, "", []item{{"other", i}})
	}
	for _, old := range []string{"missing", one.Cursor} {
		u, err := Diff(&h, old, []item{a, b})
		if err != nil || u.Base != "" || len(u.Items) != 2 {
			t.Fatal(u, err)
		}
	}
}

func TestConcurrentSnapshots(t *testing.T) {
	var h History
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			cursor := ""
			for j := range 30 {
				u, err := Diff(&h, cursor, []item{{"common", 1}, {fmt.Sprint(i), j}})
				if err != nil || u == nil || (u.Base != "" && u.Base != cursor) {
					t.Errorf("%v %v", u, err)
					return
				}
				cursor = u.Cursor
			}
		})
	}
	wg.Wait()
}
