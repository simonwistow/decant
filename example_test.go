package decant_test

import (
	"fmt"

	"github.com/simonwistow/decant"
)

func Example() {
	c := decant.New()
	p, _ := c.AddProducer(decant.Producer{Name: "Domaine Exemple"})
	w, _ := c.AddWine(decant.Wine{
		ProducerID: p.ID, Name: "Riesling", Vintage: 2018,
		Colour: decant.ColourWhite, Style: decant.StyleStill,
	})

	// Two bottles in the cool room and one in the fridge.
	c.AddBottles(decant.Bottle{WineID: w.ID, Location: decant.Location{Path: []string{"Cool Room"}}}, 2)
	b, _ := c.AddBottle(decant.Bottle{WineID: w.ID, Location: decant.Location{Path: []string{"Fridge"}}})

	// Drink the fridge bottle. Every detail of a removal is optional.
	c.RemoveBottle(b.ID, &decant.Removal{Reason: decant.RemovalDrunk})

	fmt.Println(len(c.Bottles()), "bottles,", len(c.InCellar()), "still in the cellar")
	// Output: 3 bottles, 2 still in the cellar
}
