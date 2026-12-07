// Package all registers every codec decant ships. Import it for its side
// effect when a program should handle any supported format:
//
//	import _ "github.com/simonwistow/decant/codec/all"
package all

import (
	_ "github.com/simonwistow/decant/codec/cave"          // Cave's CSV import (and exports that share its columns)
	_ "github.com/simonwistow/decant/codec/cellarion"     // Cellarion's export and JSON/CSV import
	_ "github.com/simonwistow/decant/codec/cellartracker" // CellarTracker exports and bulk import
	_ "github.com/simonwistow/decant/codec/invintory"     // InVintory exports and spreadsheet import
	_ "github.com/simonwistow/decant/codec/macave"        // Ma Cave à Vins's CSV export (and import, assumed the same)
	_ "github.com/simonwistow/decant/codec/native"        // decant's lossless JSON and CSV
	_ "github.com/simonwistow/decant/codec/oenari"        // OENARI's CSV backup and import
	_ "github.com/simonwistow/decant/codec/oeni"          // Oeni's Excel import template
	_ "github.com/simonwistow/decant/codec/oeno"          // Oeno by Vintec's CSV export (read only)
	_ "github.com/simonwistow/decant/codec/ploc"          // Ploc's export files (and import, assumed the same)
	_ "github.com/simonwistow/decant/codec/saignee"       // Saignée's CSV import templates
	_ "github.com/simonwistow/decant/codec/sommo"         // Sommo's cellar inventory template
	_ "github.com/simonwistow/decant/codec/vaultsomm"     // VaultSomm's CSV import template
	_ "github.com/simonwistow/decant/codec/vinocell"      // VinoCell exports and CSV import
	_ "github.com/simonwistow/decant/codec/vivino"        // Vivino's exports (read only)
)
