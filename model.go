package decant

// Colour is a wine's colour. Apps disagree about how to name wine types, so
// colour and [Style] are kept separate: InVintory's "rose_sparkling" is
// ColourRose plus StyleSparkling.
type Colour string

const (
	ColourRed    Colour = "red"
	ColourWhite  Colour = "white"
	ColourRose   Colour = "rose"
	ColourOrange Colour = "orange"
)

// Style is how a wine is made, independent of its colour.
type Style string

const (
	StyleStill     Style = "still"
	StyleSparkling Style = "sparkling"
	StyleFortified Style = "fortified"
	StyleDessert   Style = "dessert"
	StyleSake      Style = "sake"
	StyleSpirit    Style = "spirit"
	StyleOther     Style = "other"
)

// RemovalReason says why a bottle left the cellar. It is optional: a bottle
// can be removed without giving a reason.
type RemovalReason string

const (
	RemovalDrunk   RemovalReason = "drunk"
	RemovalGifted  RemovalReason = "gifted"
	RemovalSold    RemovalReason = "sold"
	RemovalSpoiled RemovalReason = "spoiled" // corked, cooked, oxidised
	RemovalLost    RemovalReason = "lost"    // missing, broken
	RemovalOther   RemovalReason = "other"
)

var (
	validColours = map[Colour]bool{ColourRed: true, ColourWhite: true, ColourRose: true, ColourOrange: true}
	validStyles  = map[Style]bool{StyleStill: true, StyleSparkling: true, StyleFortified: true,
		StyleDessert: true, StyleSake: true, StyleSpirit: true, StyleOther: true}
	validReasons = map[RemovalReason]bool{RemovalDrunk: true, RemovalGifted: true, RemovalSold: true,
		RemovalSpoiled: true, RemovalLost: true, RemovalOther: true}
)

// Producer makes wines.
type Producer struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	SortName string   `json:"sortName,omitempty"` // e.g. "Exemple, Château d'"
	Aliases  []string `json:"aliases,omitempty"`
	Country  string   `json:"country,omitempty"`
	Website  string   `json:"website,omitempty"`

	ExternalIDs map[string]string `json:"externalIds,omitempty"`
	Extras      map[string]string `json:"extras,omitempty"`
}

// Origin is where a wine comes from, from broadest to most specific.
type Origin struct {
	Country     string `json:"country,omitempty"`
	Region      string `json:"region,omitempty"`      // Bordeaux, California
	Subregion   string `json:"subregion,omitempty"`   // Médoc, Sonoma County
	Appellation string `json:"appellation,omitempty"` // Margaux AOC, Russian River Valley
	Vineyard    string `json:"vineyard,omitempty"`    // Hollow Oak Vineyard
	// Designation is the label's own wording beyond the wine name
	// (CellarTracker's "Designation": "Brut Réserve Spéciale").
	Designation    string `json:"designation,omitempty"`
	Classification string `json:"classification,omitempty"` // Grand Cru, DOCG
}

// Varietal is a grape in a wine, with its share if known.
type Varietal struct {
	Grape   string  `json:"grape"`
	Percent float64 `json:"percent,omitempty"` // 0 = unknown
}

// YearRange is an inclusive range of years, such as a drinking window. Either
// end may be 0 when unknown.
type YearRange struct {
	From  int `json:"from,omitempty"`
	Until int `json:"until,omitempty"`
}

// Rating is a score or verdict on a wine from someone.
//
// Scales differ: critics score out of 100, CellarTracker's community too,
// VinoCell's guides may use 20, and InVintory records a verdict ("Loved",
// "Liked", "Disliked") rather than a number. Score and Max hold a numeric
// rating; Label holds a verdict. Either or both may be set.
type Rating struct {
	Source string  `json:"source"`          // "me", "CT", "WA", "JR", …
	Score  float64 `json:"score,omitempty"` // 0 = no numeric score
	Max    float64 `json:"max,omitempty"`   // 100, 20, 5
	Label  string  `json:"label,omitempty"` // "Loved"
	Note   string  `json:"note,omitempty"`
	Date   *Date   `json:"date,omitempty"`
}

// Wine is one wine in one vintage. Its producer is referenced by ID.
type Wine struct {
	ID         string  `json:"id"`
	ProducerID string  `json:"producerId,omitempty"`
	Name       string  `json:"name"` // without the producer, where the source allows
	Vintage    Vintage `json:"vintage"`
	Colour     Colour  `json:"colour,omitempty"`
	Style      Style   `json:"style,omitempty"`

	Varietals   []Varietal `json:"varietals,omitempty"`
	Origin      Origin     `json:"origin,omitzero"`
	ABV         float64    `json:"abv,omitempty"` // percent; 0 = unknown
	DrinkWindow *YearRange `json:"drinkWindow,omitempty"`
	PeakWindow  *YearRange `json:"peakWindow,omitempty"` // VinoCell's "optimal"/"apogee"
	MarketValue *Money     `json:"marketValue,omitempty"`
	Ratings     []Rating   `json:"ratings,omitempty"` // critics, community, your own overall verdict
	Notes       string     `json:"notes,omitempty"`   // about the wine in general; per-bottle notes go on Bottle

	// ExternalIDs holds identifiers in other systems, keyed by system:
	// "lwin", "cellartracker", "vivino", "upc".
	ExternalIDs map[string]string `json:"externalIds,omitempty"`
	// Extras holds source values that have no field here, keyed
	// "<codec>:<column>", so that a round trip through decant loses nothing.
	Extras map[string]string `json:"extras,omitempty"`
}

// Location is where a bottle is kept. Path runs from the broadest place to
// the most specific, for example ["Cool Room", "Rack 2", "Top"]. Grid is set
// when the source records a rack position.
type Location struct {
	Path []string `json:"path,omitempty"`
	Grid *Grid    `json:"grid,omitempty"`
}

// Grid is a position in a rack. Zero means unknown.
type Grid struct {
	Row    int `json:"row,omitempty"`
	Column int `json:"column,omitempty"`
	Depth  int `json:"depth,omitempty"`
}

// IsZero reports whether the location is empty.
func (l Location) IsZero() bool { return len(l.Path) == 0 && l.Grid == nil }

// Purchase records how a bottle was acquired. Bottles bought together each
// carry a copy; codecs group identical purchases when a format wants that.
type Purchase struct {
	Date         *Date  `json:"date,omitempty"`
	DeliveryDate *Date  `json:"deliveryDate,omitempty"`
	Price        *Money `json:"price,omitempty"`  // per bottle
	Source       string `json:"source,omitempty"` // shop, merchant, "gift from Dad"
	Address      string `json:"address,omitempty"`
	OrderNumber  string `json:"orderNumber,omitempty"`
	Note         string `json:"note,omitempty"`
}

// Removal records a bottle leaving the cellar. Every field is optional,
// including the reason.
type Removal struct {
	Date      *Date         `json:"date,omitempty"`
	Reason    RemovalReason `json:"reason,omitempty"`
	Recipient string        `json:"recipient,omitempty"` // for gifts and sales
	Revenue   *Money        `json:"revenue,omitempty"`   // for sales
	Note      string        `json:"note,omitempty"`
}

// Tasting is an occasion when a bottle was tasted, typically when drunk.
type Tasting struct {
	Date   *Date   `json:"date,omitempty"`
	Note   string  `json:"note,omitempty"`
	Rating *Rating `json:"rating,omitempty"`
}

// Bottle is one physical bottle of a [Wine].
type Bottle struct {
	ID       string    `json:"id"`
	WineID   string    `json:"wineId"`
	SizeML   int       `json:"sizeMl"`
	Location Location  `json:"location,omitzero"`
	Purchase *Purchase `json:"purchase,omitempty"`
	AddedOn  *Date     `json:"addedOn,omitempty"` // when it was entered into the source app
	Removal  *Removal  `json:"removal,omitempty"` // nil while the bottle is in the cellar
	Tastings []Tasting `json:"tastings,omitempty"`
	Notes    string    `json:"notes,omitempty"`
	Tags     []string  `json:"tags,omitempty"`

	ExternalIDs map[string]string `json:"externalIds,omitempty"` // "invintory", "cellartracker-barcode"
	Extras      map[string]string `json:"extras,omitempty"`
}

// InCellar reports whether the bottle is still in the cellar.
func (b *Bottle) InCellar() bool { return b.Removal == nil }
