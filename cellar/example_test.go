package cellar_test

import (
	"fmt"

	"github.com/simonwistow/decant/cellar"
)

func Example() {
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
	w, _ := c.AddWine(cellar.Wine{
		ProducerID: p.ID, Name: "Riesling", Vintage: 2018,
		Colour: cellar.ColourWhite, Style: cellar.StyleStill,
	})

	// Two bottles in the cool room and one in the fridge.
	c.AddBottles(cellar.Bottle{WineID: w.ID, Location: cellar.Location{Path: []string{"Cool Room"}}}, 2)
	b, _ := c.AddBottle(cellar.Bottle{WineID: w.ID, Location: cellar.Location{Path: []string{"Fridge"}}})

	// Drink the fridge bottle. Every detail of a removal is optional.
	c.RemoveBottle(b.ID, &cellar.Removal{Reason: cellar.RemovalDrunk})

	fmt.Println(len(c.Bottles()), "bottles,", len(c.InCellar()), "still in the cellar")
	// Output: 3 bottles, 2 still in the cellar
}
