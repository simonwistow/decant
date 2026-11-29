# decant

An open-source Go library and CLI for modelling a personal wine collection and
converting it between wine cellar apps (InVintory, CellarTracker, VinoCell, …).

Module: `github.com/simonwistow/decant`. A companion website, **cellarport**,
will convert uploaded exports between formats without storing anything.

Status: early. Working so far: the data model with add/remove, and storage
in lossless JSON, CSV and SQLite. App import/export and the CLI come next.

```go
c := decant.New()
p, _ := c.AddProducer(decant.Producer{Name: "Domaine Exemple"})
w, _ := c.AddWine(decant.Wine{ProducerID: p.ID, Name: "Riesling", Vintage: 2018})
b, _ := c.AddBottle(decant.Bottle{WineID: w.ID, Location: decant.Location{Path: []string{"Fridge"}}})
c.RemoveBottle(b.ID, nil) // drunk, gifted, or just gone: the reason is optional
```

Store and reload a cellar. The backend is chosen by file extension:

```go
import (
	"github.com/simonwistow/decant/store"
	_ "github.com/simonwistow/decant/store/file"   // .json, .csv
	_ "github.com/simonwistow/decant/store/sqlite" // .db, .sqlite, sqlite://
)

s, _ := store.Open("cellar.db")
defer s.Close()
s.Save(ctx, c)
c, _ = s.Load(ctx)
```

Run the tests with `go test ./...`. To regenerate the golden JSON in
`testdata/`, run `go test -update` and review the diff.

- [Design draft](docs/design.md)
- Research: [apps and formats](docs/research/apps.md),
  [InVintory export](docs/research/invintory.md),
  [metadata sources](docs/research/data-sources.md)
- [Naming candidates](docs/naming.md)

Licence: MIT.
