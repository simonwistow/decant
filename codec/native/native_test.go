package native

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/testcellar"
)

func TestJSONRoundTripIsExact(t *testing.T) {
	c := testcellar.Full()
	data, err := EncodeJSON(c)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(c)
	got, _ := json.Marshal(back)
	if !bytes.Equal(want, got) {
		t.Errorf("round trip changed the cellar:\nwant %s\ngot  %s", want, got)
	}
	again, _ := EncodeJSON(back)
	if !bytes.Equal(data, again) {
		t.Error("encoding is not stable")
	}
	if !bytes.HasPrefix(data, []byte("{\n  \"format\": \"decant\",\n  \"version\": 1,")) {
		t.Errorf("unexpected envelope: %.80s", data)
	}
}

func TestJSONRejects(t *testing.T) {
	for name, in := range map[string]string{
		"wrong format":   `{"format":"other","version":1,"cellar":{}}`,
		"future version": `{"format":"decant","version":99,"cellar":{}}`,
		"version zero":   `{"format":"decant","version":0,"cellar":{}}`,
		"unknown field":  `{"format":"decant","version":1,"cellar":{},"extra":1}`,
		"not json":       `format: decant`,
		"bad reference":  `{"format":"decant","version":1,"cellar":{"producers":[],"wines":[],"bottles":[{"id":"b","wineId":"x","sizeMl":750}]}}`,
	} {
		if _, err := DecodeJSON([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// An empty cellar and a BOM are fine.
	if _, err := DecodeJSON([]byte("\xEF\xBB\xBF" + `{"format":"decant","version":1}`)); err != nil {
		t.Errorf("empty cellar: %v", err)
	}
}

func TestCSVRoundTripIsLossless(t *testing.T) {
	c := testcellar.Full()
	data, err := EncodeCSV(c)
	if err != nil {
		t.Fatal(err)
	}
	back, warnings, err := DecodeCSV(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	if len(warnings) > 0 {
		t.Errorf("warnings: %v", warnings)
	}
	if want, got := testcellar.Canonical(c), testcellar.Canonical(back); want != got {
		t.Errorf("round trip changed the cellar:\nwant %s\ngot  %s", want, got)
	}
	// Bottles keep their order.
	var ids []string
	for _, b := range back.Bottles() {
		ids = append(ids, b.ID)
	}
	if strings.Join(ids, ",") != "b_all,b_gone,b_nv1,b_mystery,b_nv2" {
		t.Errorf("bottle order = %v", ids)
	}
	again, _ := EncodeCSV(back)
	if !bytes.Equal(data, again) {
		t.Error("encoding is not stable")
	}
	if !bytes.HasPrefix(data, utf8BOM) {
		t.Error("no BOM")
	}
}

func TestCSVHandEdited(t *testing.T) {
	// A minimal file a person might write: only some columns, in any order,
	// a wine row without bottles, a blank line, and an unknown column.
	in := "wine_id,bottle_id,producer_id,wine_name,producer_name,vintage,size_ml,location,my_column\n" +
		"w1,b1,p1,Riesling,Marchand,2018,750,Cool Room;Top,x\n" +
		"w1,b2,p1,Riesling,Marchand,2018,1.5L,,\n" +
		",,,,,,,,\n" +
		"w2,,p1,Pinot Gris,Marchand,NV,,,\n" +
		"w1,b3,p1,Riesling (typo),Marchand,2018,750,,\n"
	_, _, err := DecodeCSV([]byte(in))
	if err == nil || !strings.Contains(err.Error(), ":3: size_ml") {
		t.Fatalf("want a size_ml error on line 3, got %v", err)
	}
	in = strings.Replace(in, "1.5L", "1500", 1)
	c, warnings, err := DecodeCSV([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Bottles()) != 3 || len(c.Wines()) != 2 || len(c.Producers()) != 1 {
		t.Errorf("got %d bottles, %d wines, %d producers", len(c.Bottles()), len(c.Wines()), len(c.Producers()))
	}
	if got := c.Bottle("b1").Location.Path; len(got) != 2 || got[1] != "Top" {
		t.Errorf("location = %q", got)
	}
	if c.Wine("w2").Vintage != cellar.NonVintage {
		t.Error("NV not parsed")
	}
	var msgs []string
	for _, w := range warnings {
		msgs = append(msgs, w.String())
	}
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, "my_column: unknown column") || !strings.Contains(joined, `line 6: wine_id: wine "w1" differs`) {
		t.Errorf("warnings = %s", joined)
	}
	if c.Wine("w1").Name != "Riesling" {
		t.Error("later conflicting row overrode the first")
	}
}

func TestCSVRejects(t *testing.T) {
	h := "producer_id,wine_id,bottle_id,wine_name,producer_name,size_ml\n"
	for name, in := range map[string]string{
		"empty":               "",
		"missing id column":   "wine_id,bottle_id\nw,b\n",
		"duplicate column":    "producer_id,wine_id,bottle_id,wine_id\n",
		"bottle without wine": h + "p,,b,,P,750\n",
		"orphan wine field":   h + "p,,,Riesling,P,\n",
		"duplicate bottle":    h + ",w,b,W,,750\n,w,b,W,,750\n",
		"bad vintage":         "producer_id,wine_id,bottle_id,wine_name,vintage\n,w,,W,1001\n",
		"bad json cell":       "producer_id,wine_id,bottle_id,wine_name,ratings\n,w,,W,{oops\n",
		"bad colour":          "producer_id,wine_id,bottle_id,wine_name,colour\n,w,,W,blue\n",
		"currency no amount":  "producer_id,wine_id,bottle_id,wine_name,market_currency\n,w,,W,USD\n",
		"broken quoting":      h + "\"p,w\n",
	} {
		if _, _, err := DecodeCSV([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestListEscaping(t *testing.T) {
	for _, items := range [][]string{{"a"}, {"a;b", `c\d`, ""}, {`\`, ";", `\;`}, {"", ""}} {
		got := splitList(joinList(items))
		if strings.Join(got, "|") != strings.Join(items, "|") || len(got) != len(items) {
			t.Errorf("%q -> %q -> %q", items, joinList(items), got)
		}
	}
}

func TestDetect(t *testing.T) {
	c := testcellar.Full()
	j, _ := EncodeJSON(c)
	v, _ := EncodeCSV(c)
	files := []codec.File{
		{Name: "a.json", Data: j}, {Name: "b.csv", Data: v},
		{Name: "other.json", Data: []byte(`{"format":"x"}`)},
		{Name: "app.csv", Data: []byte("Wine Name,Vintage\nX,2018\n")},
		{Name: "empty", Data: nil},
	}
	got := codec.Detect(files)
	var claims []string
	for _, m := range got {
		claims = append(claims, m.File+"="+m.Codec)
	}
	if strings.Join(claims, ",") != "b.csv=csv,a.json=json" {
		t.Errorf("Detect = %v", claims)
	}
	for _, name := range []string{"json", "csv"} {
		cd, err := codec.Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := cd.Encode(c)
		if err != nil {
			t.Fatal(err)
		}
		back, _, err := cd.Decode(out)
		if err != nil || testcellar.Canonical(back) != testcellar.Canonical(c) {
			t.Errorf("%s codec round trip: %v", name, err)
		}
		if _, _, err := cd.Decode(nil); err == nil {
			t.Errorf("%s: decoding no files succeeded", name)
		}
	}
}

func TestCSVZeroGridIsNoGrid(t *testing.T) {
	in := "producer_id,wine_id,bottle_id,wine_name,size_ml,grid_row,purchase_source\n,w,b,W,750,0,\n"
	c, _, err := DecodeCSV([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if b := c.Bottle("b"); b.Location.Grid != nil || b.Purchase != nil {
		t.Errorf("grid = %+v, purchase = %+v", b.Location.Grid, b.Purchase)
	}
}
