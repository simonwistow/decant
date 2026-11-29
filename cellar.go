package decant

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Errors returned by Cellar methods. Use [errors.Is] to test for them.
var (
	ErrNotFound       = errors.New("decant: not found")
	ErrDuplicateID    = errors.New("decant: duplicate ID")
	ErrInUse          = errors.New("decant: still referenced")
	ErrAlreadyRemoved = errors.New("decant: bottle already removed")
	ErrNotRemoved     = errors.New("decant: bottle is not removed")
	ErrInvalid        = errors.New("decant: invalid")
)

// table is an insertion-ordered set of entities indexed by ID.
type table[T any] struct {
	byID  map[string]*T
	order []string
}

func (t *table[T]) get(id string) *T { return t.byID[id] }

func (t *table[T]) put(id string, v *T) {
	if t.byID == nil {
		t.byID = map[string]*T{}
	}
	t.byID[id] = v
	t.order = append(t.order, id)
}

func (t *table[T]) delete(id string) {
	delete(t.byID, id)
	t.order = slices.DeleteFunc(t.order, func(s string) bool { return s == id })
}

func (t *table[T]) all() []*T {
	out := make([]*T, 0, len(t.order))
	for _, id := range t.order {
		out = append(out, t.byID[id])
	}
	return out
}

// Cellar is a wine collection: producers, wines and bottles.
//
// The getters return pointers into the cellar, so callers can edit an entity
// in place. Don't change an entity's ID, or the IDs it refers to (a wine's
// ProducerID, a bottle's WineID), through such a pointer: use the Cellar's
// methods, which keep references consistent. Call [Cellar.Validate] after
// editing in place if in doubt.
//
// The zero value is an empty cellar ready to use.
type Cellar struct {
	producers table[Producer]
	wines     table[Wine]
	bottles   table[Bottle]
}

// New returns an empty cellar.
func New() *Cellar { return &Cellar{} }

// newID returns a random ID with a type prefix, such as "b_3f9c2a1e7d4b8c06".
func newID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("decant: crypto/rand failed: " + err.Error())
	}
	return prefix + hex.EncodeToString(b[:])
}

func (c *Cellar) idTaken(id string) bool {
	return c.producers.get(id) != nil || c.wines.get(id) != nil || c.bottles.get(id) != nil
}

func (c *Cellar) assignID(id *string, prefix string) error {
	*id = strings.TrimSpace(*id)
	if *id == "" {
		for {
			*id = newID(prefix)
			if !c.idTaken(*id) {
				return nil
			}
		}
	}
	if c.idTaken(*id) {
		return fmt.Errorf("%w: %q", ErrDuplicateID, *id)
	}
	return nil
}

// AddProducer adds p and returns the stored copy. If p.ID is empty a new ID
// is assigned. The name is required.
func (c *Cellar) AddProducer(p Producer) (*Producer, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	p = p.clone()
	if err := c.assignID(&p.ID, "p_"); err != nil {
		return nil, err
	}
	c.producers.put(p.ID, &p)
	return &p, nil
}

// AddWine adds w and returns the stored copy. If w.ID is empty a new ID is
// assigned. The name is required, and the producer, if given, must exist.
func (c *Cellar) AddWine(w Wine) (*Wine, error) {
	if err := c.validateWine(&w); err != nil {
		return nil, err
	}
	w = w.clone()
	if err := c.assignID(&w.ID, "w_"); err != nil {
		return nil, err
	}
	c.wines.put(w.ID, &w)
	return &w, nil
}

// AddBottle adds b and returns the stored copy. If b.ID is empty a new ID is
// assigned; if b.SizeML is 0 it defaults to [Standard]. The wine must exist.
func (c *Cellar) AddBottle(b Bottle) (*Bottle, error) {
	if b.SizeML == 0 {
		b.SizeML = Standard
	}
	if err := c.validateBottle(&b); err != nil {
		return nil, err
	}
	b = b.clone()
	if err := c.assignID(&b.ID, "b_"); err != nil {
		return nil, err
	}
	c.bottles.put(b.ID, &b)
	return &b, nil
}

// AddBottles adds n copies of b, each with a new ID, and returns them. b.ID
// must be empty. Nothing is added if any copy fails.
func (c *Cellar) AddBottles(b Bottle, n int) ([]*Bottle, error) {
	if n < 1 {
		return nil, fmt.Errorf("%w: quantity %d", ErrInvalid, n)
	}
	if b.ID != "" {
		return nil, fmt.Errorf("%w: AddBottles needs an empty ID, got %q", ErrInvalid, b.ID)
	}
	out := make([]*Bottle, 0, n)
	for range n {
		nb, err := c.AddBottle(b)
		if err != nil {
			for _, added := range out {
				c.bottles.delete(added.ID)
			}
			return nil, err
		}
		out = append(out, nb)
	}
	return out, nil
}

// Producer returns the producer with the given ID, or nil.
func (c *Cellar) Producer(id string) *Producer { return c.producers.get(id) }

// Wine returns the wine with the given ID, or nil.
func (c *Cellar) Wine(id string) *Wine { return c.wines.get(id) }

// Bottle returns the bottle with the given ID, or nil.
func (c *Cellar) Bottle(id string) *Bottle { return c.bottles.get(id) }

// Producers returns all producers in the order they were added.
func (c *Cellar) Producers() []*Producer { return c.producers.all() }

// Wines returns all wines in the order they were added.
func (c *Cellar) Wines() []*Wine { return c.wines.all() }

// Bottles returns all bottles, including removed ones, in the order they were
// added.
func (c *Cellar) Bottles() []*Bottle { return c.bottles.all() }

// InCellar returns the bottles that haven't been removed.
func (c *Cellar) InCellar() []*Bottle {
	return c.filterBottles(func(b *Bottle) bool { return b.InCellar() })
}

// BottlesOf returns every bottle of the given wine, including removed ones.
func (c *Cellar) BottlesOf(wineID string) []*Bottle {
	return c.filterBottles(func(b *Bottle) bool { return b.WineID == wineID })
}

// WinesBy returns every wine made by the given producer.
func (c *Cellar) WinesBy(producerID string) []*Wine {
	var out []*Wine
	for _, w := range c.wines.all() {
		if w.ProducerID == producerID {
			out = append(out, w)
		}
	}
	return out
}

func (c *Cellar) filterBottles(keep func(*Bottle) bool) []*Bottle {
	var out []*Bottle
	for _, b := range c.bottles.all() {
		if keep(b) {
			out = append(out, b)
		}
	}
	return out
}

// RemoveBottle marks a bottle as having left the cellar. r may be nil, or
// have any of its fields empty, including the reason. The bottle and its
// history stay in the cellar; use [Cellar.DeleteBottle] to erase it.
func (c *Cellar) RemoveBottle(id string, r *Removal) error {
	b := c.bottles.get(id)
	if b == nil {
		return fmt.Errorf("%w: bottle %q", ErrNotFound, id)
	}
	if b.Removal != nil {
		return fmt.Errorf("%w: %q", ErrAlreadyRemoved, id)
	}
	if r == nil {
		r = &Removal{}
	}
	if err := r.validate(); err != nil {
		return err
	}
	clone := Bottle{Removal: r}.clone().Removal
	b.Removal = clone
	return nil
}

// RestoreBottle undoes [Cellar.RemoveBottle], putting the bottle back in the
// cellar.
func (c *Cellar) RestoreBottle(id string) error {
	b := c.bottles.get(id)
	if b == nil {
		return fmt.Errorf("%w: bottle %q", ErrNotFound, id)
	}
	if b.Removal == nil {
		return fmt.Errorf("%w: %q", ErrNotRemoved, id)
	}
	b.Removal = nil
	return nil
}

// DeleteBottle erases a bottle entirely, as if it had never been added.
func (c *Cellar) DeleteBottle(id string) error {
	if c.bottles.get(id) == nil {
		return fmt.Errorf("%w: bottle %q", ErrNotFound, id)
	}
	c.bottles.delete(id)
	return nil
}

// DeleteWine erases a wine. It fails with [ErrInUse] while any bottle,
// removed or not, refers to it.
func (c *Cellar) DeleteWine(id string) error {
	if c.wines.get(id) == nil {
		return fmt.Errorf("%w: wine %q", ErrNotFound, id)
	}
	if n := len(c.BottlesOf(id)); n > 0 {
		return fmt.Errorf("%w: wine %q has %d bottles", ErrInUse, id, n)
	}
	c.wines.delete(id)
	return nil
}

// DeleteProducer erases a producer. It fails with [ErrInUse] while any wine
// refers to it.
func (c *Cellar) DeleteProducer(id string) error {
	if c.producers.get(id) == nil {
		return fmt.Errorf("%w: producer %q", ErrNotFound, id)
	}
	if n := len(c.WinesBy(id)); n > 0 {
		return fmt.Errorf("%w: producer %q has %d wines", ErrInUse, id, n)
	}
	c.producers.delete(id)
	return nil
}

// Validate checks every entity and every reference between them. Add methods
// already validate, so this matters after editing entities in place.
func (c *Cellar) Validate() error {
	var errs []error
	seen := map[string]bool{}
	dup := func(id string) {
		if seen[id] {
			errs = append(errs, fmt.Errorf("%w: %q", ErrDuplicateID, id))
		}
		seen[id] = true
	}
	for _, id := range c.producers.order {
		p := c.producers.get(id)
		dup(p.ID)
		if p.ID != id {
			errs = append(errs, fmt.Errorf("%w: producer %q changed its ID to %q", ErrInvalid, id, p.ID))
		}
		if err := p.validate(); err != nil {
			errs = append(errs, err)
		}
	}
	for _, id := range c.wines.order {
		w := c.wines.get(id)
		dup(w.ID)
		if w.ID != id {
			errs = append(errs, fmt.Errorf("%w: wine %q changed its ID to %q", ErrInvalid, id, w.ID))
		}
		if err := c.validateWine(w); err != nil {
			errs = append(errs, err)
		}
	}
	for _, id := range c.bottles.order {
		b := c.bottles.get(id)
		dup(b.ID)
		if b.ID != id {
			errs = append(errs, fmt.Errorf("%w: bottle %q changed its ID to %q", ErrInvalid, id, b.ID))
		}
		if err := c.validateBottle(b); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (p *Producer) validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: producer %q has no name", ErrInvalid, p.ID)
	}
	return nil
}

func (c *Cellar) validateWine(w *Wine) error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%w: wine %q: "+format, append([]any{ErrInvalid, w.ID}, args...)...))
	}
	if strings.TrimSpace(w.Name) == "" {
		bad("no name")
	}
	if w.ProducerID != "" && c.producers.get(w.ProducerID) == nil {
		errs = append(errs, fmt.Errorf("%w: wine %q: producer %q", ErrNotFound, w.ID, w.ProducerID))
	}
	if !w.Vintage.Valid() {
		bad("vintage %d", int(w.Vintage))
	}
	if w.Colour != "" && !validColours[w.Colour] {
		bad("colour %q", w.Colour)
	}
	if w.Style != "" && !validStyles[w.Style] {
		bad("style %q", w.Style)
	}
	if w.ABV < 0 || w.ABV > 100 {
		bad("ABV %v", w.ABV)
	}
	for _, v := range w.Varietals {
		if strings.TrimSpace(v.Grape) == "" || v.Percent < 0 || v.Percent > 100 {
			bad("varietal %+v", v)
		}
	}
	for _, r := range []*YearRange{w.DrinkWindow, w.PeakWindow} {
		if r != nil && r.From != 0 && r.Until != 0 && r.From > r.Until {
			bad("window %d-%d ends before it starts", r.From, r.Until)
		}
	}
	return errors.Join(errs...)
}

func (c *Cellar) validateBottle(b *Bottle) error {
	var errs []error
	if c.wines.get(b.WineID) == nil {
		errs = append(errs, fmt.Errorf("%w: bottle %q: wine %q", ErrNotFound, b.ID, b.WineID))
	}
	if b.SizeML <= 0 {
		errs = append(errs, fmt.Errorf("%w: bottle %q: size %d ml", ErrInvalid, b.ID, b.SizeML))
	}
	if b.Removal != nil {
		if err := b.Removal.validate(); err != nil {
			errs = append(errs, fmt.Errorf("bottle %q: %w", b.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (r *Removal) validate() error {
	if r.Reason != "" && !validReasons[r.Reason] {
		return fmt.Errorf("%w: removal reason %q", ErrInvalid, r.Reason)
	}
	return nil
}

// cellarJSON is the JSON shape of a Cellar. Versioning and the file envelope
// belong to the native codec; this is just the content.
type cellarJSON struct {
	Producers []*Producer `json:"producers"`
	Wines     []*Wine     `json:"wines"`
	Bottles   []*Bottle   `json:"bottles"`
}

// MarshalJSON implements [json.Marshaler]. Entities appear in the order they
// were added.
func (c *Cellar) MarshalJSON() ([]byte, error) {
	return json.Marshal(cellarJSON{
		Producers: c.producers.all(),
		Wines:     c.wines.all(),
		Bottles:   c.bottles.all(),
	})
}

// UnmarshalJSON implements [json.Unmarshaler]. It replaces the cellar's
// contents, validating every entity and reference; on error the cellar is
// left unchanged. Unknown fields are an error, because silently dropping
// them would lose data on the next save.
func (c *Cellar) UnmarshalJSON(data []byte) error {
	var j cellarJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // a field this version doesn't know would be lost on the next save
	if err := dec.Decode(&j); err != nil {
		return err
	}
	var fresh Cellar
	for _, p := range j.Producers {
		if p == nil || p.ID == "" {
			return fmt.Errorf("%w: producer without an ID", ErrInvalid)
		}
		if _, err := fresh.AddProducer(*p); err != nil {
			return err
		}
	}
	for _, w := range j.Wines {
		if w == nil || w.ID == "" {
			return fmt.Errorf("%w: wine without an ID", ErrInvalid)
		}
		if _, err := fresh.AddWine(*w); err != nil {
			return err
		}
	}
	for _, b := range j.Bottles {
		if b == nil || b.ID == "" {
			return fmt.Errorf("%w: bottle without an ID", ErrInvalid)
		}
		if b.SizeML == 0 {
			return fmt.Errorf("%w: bottle %q has no size", ErrInvalid, b.ID)
		}
		if _, err := fresh.AddBottle(*b); err != nil {
			return err
		}
	}
	*c = fresh
	return nil
}
