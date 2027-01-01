package regression

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestDenoDeclarations(t *testing.T) {
	const original = `Deno.test("same", ()=>{});
Deno.test('line', ()=>{ throw Error("broken") });
`
	const next = `Deno.test("same", ()=>{});
Deno.test('line', ()=>{ assertEquals(input(), 'text') });
/*
Deno.test("commented",example);
*/
const output=` + "`" + `
Deno.test("fixture",example);
` + "`" + `;
  Deno.test(
 "extra",
 async () => {
 const sample = "Deno.test('another',example)";
 if (sample) await test(")");
 },
);
for (const id of names) {
 Deno.test(id, example);
}
Deno.test("repeat", first);
Deno.test("repeat", second);
`
	var tests TestChanges
	if err := tests.Add(nil, "tests/x_test.ts", original, next); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tests.DenoTests["tests/x_test.ts"], []string{"extra", "line"}) {
		t.Fatal(tests.DenoTests)
	}
}

func TestDenoEnforcesDeclaredNames(t *testing.T) {
	files := []string{"lib/x_test.ts"}
	edits := TestChanges{DenoTests: map[string][]string{files[0]: {"one() handles empty", "two"}}}
	run := func(result string, exit int) Observation {
		o := edits.Inspect("TAP version 14\n# ./lib/x_test.ts\n"+result+"\n1..3\n", exit, files)
		o.Args = []string{"deno", "test", "--reporter=tap"}
		raw, err := json.Marshal(o)
		if err != nil || strings.Contains(string(raw), "one()") || strings.Contains(string(raw), "lib/x_test") {
			t.Fatal("leaked test names")
		}
		if _, err = ReadObservation(raw); err != nil {
			t.Fatal(err)
		}
		return o
	}
	const pass = "ok 1 - sibling\nok 2 - one() handles empty\nok 3 - two"
	a := run(pass, 0)
	b := run(strings.Replace(pass, "ok 2", "not ok 2", 1), 1)
	if a.TestScope != scopeMatched || b.TestScope != scopeMatched || Compare(a, b) != nil {
		t.Fatal(a, b)
	}
	for _, name := range []string{"older", "two # SKIP", "two # TODO", "Two", "two extra", "one() handles empty"} {
		if o := run(strings.Replace(pass, "two", name, 1), 0); o.Green() || o.TestScope != scopeMissing {
			t.Error(name, o)
		}
	}
	if o := run("ok 1 - sibling\nok 2 - one() handles empty\n# ./lib/y_test.ts\nok 3 - two", 0); o.TestScope != scopeMissing {
		t.Error(o)
	}
	if other := run("not "+pass, 1); other.TestScope != scopeUnrelated || Compare(a, other) == nil {
		t.Error(other)
	}
	if wrong := edits.Inspect("tests/test_x.py::test_two PASSED\n1 passed in 0.32s", 0, files); wrong.TestScope != scopeMissing {
		t.Fatal(wrong)
	}
}

func TestDenoNamesRequireComparableDeclarations(t *testing.T) {
	// A delimiter in a regular expression is not reliably parseable with
	// the simple scanner. Do not infer that pre-existing tests are new.
	const prior = "const close = /[)]/;\nDeno.test(\"same\", fn);\n"
	const next = "const close = /x/;\nDeno.test(\"same\", fn);\n"
	for _, pair := range [][2]string{{prior, next}, {next, prior}, {next, next},
		{"", "Deno.test(makeName(), fn);\nDeno.test(\"escape\\n\", fn);"},
		{"", "if (flag) {\nDeno.test(\"conditional\", fn);\n}"},
		{"", "Deno.test(\"duplicate\", fn);\nDeno.test(\"duplicate\", other);\n"},
	} {
		var changes TestChanges
		if err := changes.Add(nil, "example_test.ts", pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
		if len(changes.DenoTests) != 0 {
			t.Errorf("%q: inferred %v", pair, changes.DenoTests)
		}
	}
}

func TestDenoTestsRoundTrip(t *testing.T) {
	var original, restored TestChanges
	const name = "数字 + empty"
	for _, file := range []string{"lib/x_test.ts", "feature/y.test.js"} {
		if err := original.Add(nil, file, "", "Deno.test(\""+name+"\", fn)"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"lib/x_test.ts", "feature/y.test.js"} {
		if !slices.Equal(restored.DenoTests[file], []string{name}) {
			t.Fatal(restored)
		}
	}
	files := []string{"lib/x_test.ts", "feature/y.test.js"}
	stream := "TAP version 14\n# ./lib/x_test.ts\nok 1 - " + name + "\n# ./feature/y.test.js\nok 2 - " + name + "\n1..2\n"
	check := restored.Inspect(stream, 0, files)
	check.Args = []string{"deno", "test", "--reporter=tap"}
	if !check.Green() || check.TestScope != scopeMatched {
		t.Fatal(check)
	}
	check = restored.Inspect(strings.Replace(stream, "./feature/y.test.js", "./lib/x_test.ts", 1), 0, files)
	check.Args = []string{"deno", "test", "--reporter=tap"}
	if check.Green() || check.TestScope != scopeMissing {
		t.Fatal(check)
	}
}
