# Wine cellar apps: landscape and formats

Researched 2026-11-27 from web sources (links inline). No accounts were used.
Items marked **unverified** need a real export or a real import test.

**2026-11-28 update:** Simon supplied real files: CellarTracker's bulk template
and a browser export, VinoCell's three exports and its import template, and
InVintory's import template and past-bottles export. Sections marked
**(observed)** come from those files and override the web research. The files
are in git-ignored `data/`.

### Summary of what the real files changed

- **VinoCell import is automated, strict, and per wine.** The template is a
  fixed column order of 36 columns and must be UTF-8 CSV, with at most **500
  wines per file**.
  - It has quantity columns (`Bottles Stored - quantity`,
    `Bottles Gone - quantity`) but **no location columns**. Exporting to VinoCell
    therefore loses locations.
  - Several columns accept only fixed values (see below).
- **VinoCell export is comma-separated**, not tab-separated. It is UTF-16 LE with
  a BOM, CRLF line endings, and every field quoted. There is a fourth file,
  *ratings*, with `Date, Guide, Score, Notes`.
- **The CellarTracker bulk template headers are confirmed**, and they match the
  WebQuery `Bottles` names.
- **The CellarTracker browser export is Windows-1252** with CRLF and every field
  quoted. That's now confirmed.
- **InVintory's import accepts purchase price/date, source and notes**, despite
  its help page not listing them.
- **InVintory's past-bottles export has no removal date or reason.** See
  [invintory.md](invintory.md).

## Headline findings

1. **The big importers are run by people, not machines.** CellarTracker's bulk
   import is emailed to staff, and the user then maps wine names by hand.
   InVintory's spreadsheet import is "submitted to our team", with up to a week's
   wait. "Accepted by the importer" therefore means *conforms to their documented
   spreadsheet spec*. We can't run an automated round-trip test against either.
2. **CellarTracker is now behind AWS WAF bot protection**, so live fetching via
   `xlquery.asp` is unreliable. Design around files the user downloads in a browser.
3. **Removed/consumed bottles live in separate exports** in every app that has
   them:
   - InVintory: the "Past bottles" export
   - CellarTracker: `Table=Consumed` / `Table=Bottles`
   - VinoCell: a "bottles gone" file

   An import must accept *several files* that make up one collection.
4. **Encodings differ a lot**:
   - InVintory: UTF-8 with BOM, CSV.
   - VinoCell: **UTF-16 LE tab-separated**, despite the `.csv` extension.
   - CellarTracker browser export: Windows-1252 (one source).
   - CellarTracker WebQuery: UTF-8 with HTML entities.
   - Ma Cave à Vins: `;`-separated, column names localised.

## Landscape

| App | Status | Import | Export | Priority |
|---|---|---|---|---|
| CellarTracker | Alive; ~888k users claimed | Bulk spreadsheet, processed by staff | Web export dialog; `xlquery.asp` (CSV/TSV/XML/HTML) | **1** |
| InVintory | Alive; iOS/Android/web; subscription | Spreadsheet (CSV/XLSX, matched by people); CellarTracker by login; Vivino file | CSV by bottle, CSV by label, past bottles | **1** |
| VinoCell | Alive; iOS one-off $9.99; cloud web | "CSV and Excel" (spec undocumented) | UTF-16 TSV, 3 files | **1** |
| VaultSomm | Alive; web; valuation | CSV only; template, plus a header-alias table | CSV (`vaultsomm-cellar.csv`) | 2 |
| Saignée | Alive; web | CSV templates; header matching and remapping; CellarTracker CSV as is | CSV on paid plans (columns unknown); PDF | 2 |
| Sommo | Alive; iOS/web | CSV/XLSX, any layout, user-confirmed mapping; CellarTracker preset | CSV zip or XLSX (columns unknown) | 2 |
| Vivino | Alive; mass market | None found | Cellar CSV; account data zip | 2 (import only) |
| Oeni | Alive; iOS/web; FR | Excel template with drop-downs | Insurance PDF only | 2 |
| Cave | New; iPhone/iPad; free | CSV, documented, with aliases; CellarTracker CSV | CSV, one row per bottle (columns unknown) | 2 |
| OENARI | New; iOS/web | CSV/XLS/XLSX, documented; maps other apps' columns | CSV backup; Excel full backup | 2 |
| Vinotag | Alive; tiny | None | Excel | 4 |
| Ma Cave à Vins | EU niche; iPhone/Android; FR and DE | Unknown (assumed the same file as the export) | `;`-separated CSV, headers in the app's language; read by Cellarion | 3 (done from Cellarion's facts) |
| Ploc | FR | Unknown (assumed the same files as the export) | Vins.csv, Caves.csv, Achats-Consos.csv, Producteurs.csv, joined on IdVin | 3 (done from Cellarion's facts) |
| Oeno (Vintec) | Free; Vivino label scanning; Cellarion says it has shut down | None found | Two-section CSV (cabinets, then bottles), read by Cellarion | 3 (import only; done from Cellarion's facts) |
| Cellarion | Open source (AGPL), self-hostable, active | JSON (its export, or an array of bottles) and CSV with the same camelCase fields | data.json, alone or zipped with photos | 2 (done) |
| Vinify | Restaurant and shop software, NO | AI reads any sheet, PDF or photo, CellarTracker exports included | Wine list as Excel; accountant XLSX | skip |
| Vintr | iPhone; FR | None found | None found | skip |
| CellarAged | Launched 2026-03, web | CellarTracker exports | ? | — |
| Delectable | Dormant since 2021 | — | — | skip |
| Vincellar (Vinfolio) | Shut down 2025-03 | — | — | skip |
| Drync | Defunct | — | — | skip |

Not established: WineOwners, Cellar Book.

## CellarTracker

### Export

Two routes ([support/29](https://support.cellartracker.com/article/29-exporting-data)):

- **Web UI**: desktop site → a view → Export. You choose the columns, and the
  dialog remembers them, so headers vary between users. One parser reports
  Windows-1252, a 25-row truncation trap ("only wines on this page"), and
  drifting headers such as `MyScore` vs `MY`. **Unverified**: only one source.
- **WebQuery**:
  `xlquery.asp?Format=csv|tab|xml|html&Table=…`.
  - Tables: `List, Inventory, Notes, PrivateNotes, Purchase, Pending, Consumed,
    Availability, Tag, ProReview, Bottles, FoodTags`.
  - `Location=1` adds Location and Bin.

Real WebQuery headers, taken from fixtures in
[Cellarion](https://github.com/jagduvi1/Cellarion/tree/HEAD/frontend/src/utils/__fixtures__/cellartracker/webquery).
That project is AGPL, so use these facts only and copy no code.

- **Bottles** (all bottles; `BottleState` -1 pending / 1 in stock / 0 consumed).
  This is the closest match to the bulk-import columns:
  `BottleState,iWine,Vintage,Wine,Locale,Quantity,BottleSize,Location,Bin,Store,PurchaseDate,DeliveryDate,BottleCost,BottleCostCurrency,BottleNote,PurchaseNote,ConsumptionDate,ConsumptionType,ShortType,ConsumptionNote,ConsumptionRevenue,ConsumptionRevenueCurrency`
- **List**:
  `iWine,WineBarcode,Quantity,Pending,Location,Bin,Size,Price,Valuation,MyValue,WBValue,CTValue,MenuPrice,Currency,Vintage,Wine,Locale,Country,Region,SubRegion,Appellation,Producer,SortProducer,Type,Varietal,MasterVarietal,Designation,Vineyard,<~30 critic-initial columns WA,WS,IWC,BH,…>,CT,MY,BeginConsume,EndConsume,UPC`
- **Inventory** (one row per bottle): adds `Barcode,ExchangeRate,NativePrice,NativePriceCurrency,StoreName,PurchaseDate,BottleNote,Color,Category,CNotes,PNotes`
- **Consumed**: `iConsumed,iWine,Type,Consumed,…,ShortType,…,Revenue,RevenueCurrency,ConsumptionNote,PurchaseNote,BottleNote,Location,Bin,…`
- **Purchase/Pending**: `iWine,iPurchase,PurchaseDate,DeliveryDate,StoreName,…,Quantity,Remaining,OrderNumber,Delivered,…`

Quirks (from parser comments, not official):

- Vintage `1001` means NV, and `9999` means unknown.
- `(n/a)`, `(pending)` and `(unknown)` are placeholders.
- Characters outside Latin-1 arrive as HTML entities (`Feteasc&#259;`).
- `CT` is the community score; `MY` is the user's own score.

`iWine` is CellarTracker's wine+vintage ID. We should keep it in `ExternalIDs`.

### Browser export (observed: `bottles.csv`, 6 rows, My Cellar view)

- Encoding: Windows-1252, CRLF, every field quoted.
- Header:
  `iWine,Type,Color,Category,Size,Currency,Value,Price,TotalQuantity,Quantity,Pending,Vintage,Wine,Locale,Producer,Varietal,MasterVarietal,Designation,Vineyard,Country,Region,SubRegion,Appellation,BeginConsume,EndConsume,WindowSource,LikeVotes,LikePercent,LikeIt,PNotes,PScore,CNotes,CScore,WA,WAWeb,IWC,IWCWeb,WS,WSWeb,WE,WEWeb,BR,BRWeb,GV,GVWeb,LF,LFWeb,LD,LDWeb,SJ,SJWeb,GA,GAWeb,WWR,WWRWeb,TT,TTWeb,FP,FPWeb`
- The rows are **per wine with Quantity, and have no Location/Bin**. This is a
  different column set from the WebQuery `List`, so browser exports need their
  own header fingerprint.
- `Type` combines colour and style (`White - Sparkling`, `Rosé - Sparkling`),
  while `Color` and `Category` (`Sparkling`/`Dry`) split them.
- Confirmed:
  - Vintage `1001` means NV.
  - `BeginConsume`/`EndConsume` `9999` means no window.
  - `Unknown` is a placeholder in Vineyard, SubRegion and Designation.
  - `Region` can repeat the country (`Italy`).
  - `Locale` is `Country, Region, [SubRegion,] Appellation`.
  - `Value`/`Price` of `0` means unset.
  - `CNotes` is a *count* of community notes, not text.

### Bottle-level browser export (observed: `bottle-level.csv`, 8 rows)

- Windows-1252, CRLF, every field quoted. **One row per bottle, including
  consumed ones.**
- Header:
  `BottleState,Barcode,iWine,Vintage,Wine,Locale,Country,Region,SubRegion,Appellation,Producer,SortProducer,Type,Varietal,MasterVarietal,Designation,Vineyard,Quantity,BottleSize,Location,Bin,Store,PurchaseDate,DeliveryDate,BottleCost,BottleCostCurrency,BottleNote,PurchaseNote,ConsumptionDate,ConsumptionType,ShortType,ConsumptionNote,ConsumptionRevenue,ConsumptionRevenueCurrency,BeginConsume,EndConsume`
- **This is the best CellarTracker import source.** Its names line up almost
  exactly with the bulk template (`BottleState`, `Location`, `Bin`, `Store`,
  `PurchaseDate`, `BottleCost*`, `Consumption*`), so it round-trips cleanly.
- Values seen:
  - `BottleState` 1/0.
  - `Barcode` is CellarTracker's own 10-digit bottle code, **zero-padded**
    (`0123456789`), so keep it as a string.
  - Dates are `11/28/2026` (M/D/YYYY).
  - `ConsumptionType` `Drank from my cellar`, `ShortType` `Drank`.
  - `Store` `Unknown` and `BottleCost` `0` mean unset.
  - `BeginConsume`/`EndConsume` are *empty* here, but `9999` in the list view.
  - `SortProducer` is `Exemple, Château d'`.
- It has no colour/category split; only `Type` (`White - Sparkling`) is present.

### Import (bulk, done by staff)

[support/26](https://support.cellartracker.com/article/26-migrating-from-another-system):

- Email Excel/CSV/TSV to support. Staff "de-stem" the file, then the user maps
  wine names in the "fermenter", then the wines are imported. About 1–2 days.
- Template: `https://www.cellartracker.com/bulktemplate.xlsx`. It's blocked by
  WAF for bots, so **we need it downloaded in a browser**.
- **Required:** Vintage, UserWine1, Quantity, BottleSize.
- Optional: Bottle State, UserWine2–8, location and bin, current value,
  begin/end drinking, store, purchase/delivery dates, cost and currency,
  bottle/purchase/private notes, consumption date/type/note/revenue, public
  tasting note and rating (50–100), review scores.
- **One row per location/bin.** Bottle State `0` means consumed, and `-1` means
  pending.
- **Template headers (observed, `bulktemplate.xlsx`, one sheet named
  `YourNameHere`, header row only):**
  `BottleState, Vintage, UserWine1, UserWine2, UserWine3, UserWine4, UserWine5, UserWine6, UserWine7, UserWine8, Quantity, BottleSize, Location, Bin, Valuation, BeginConsume, EndConsume, Store, PurchaseDate, DeliveryDate, BottleCost, BottleCostCurrency, BottleNote, PurchaseNote, PrivateNote, ConsumptionDate, ConsumptionType, ConsumptionNote, ConsumptionRevenue, ConsumptionRevenueCurrency, TastingNotes, Rating, Defective, WA, WAText, WABegin, WAEnd, WS, WSText, WSBegin, WSEnd, WE, WEText, WEBegin, WEEnd`
  - The Philmod converter's names (`BeginDrinking`, `Cost`, `PublicTastingNote`)
    **don't match the template**. Use the template's names.
  - `UserWine1..8` are free-text wine-description parts, which staff match by
    hand. The template doesn't say what each one means. We'll use producer, wine
    name, appellation, region, country and colour.

## InVintory

The export is documented in detail in [invintory.md](invintory.md) from your
real files. In addition:

- **Past bottles** (removed) export separately from the Past bottles screen.
  It adds removal date, reason and note, plus your latest rating and review.
  **We need a sample.**
- Custom fields need a paid plan.

### Import

[help](https://invintory.com/help/importing-exporting/how-to-import-your-collection/),
[spec](https://invintory.com/help/importing-exporting/how-to-prepare-your-spreadsheet-for-import/):

- Web only: Bottles → Import → Import spreadsheet → Submit to our team. The
  wait is up to a week.
- Re-importing creates duplicates, because imports never merge.
- `.csv` or `.xlsx`.
- **Required:** `Vintage` (4 digits / `NV` / blank), `Producer`, `Wine name`.
- Optional:
  - `Size`: accepts many spellings; default 750ml
  - `Quantity`: 1–1000
  - `Cellar or fridge name`
  - `Wine type`: Red, White, Rosé, Red Sparkling, White Sparkling, Rosé Sparkling,
    Fortified, Dessert, Orange, Sake, Distillate. These spellings differ from the
    export's `rose_sparkling` etc.
  - `Grapes`
  - `Currency` (ISO)
  - `Removal date`: the bottle goes to Past bottles
  - `Custom bottle location`
- Header matching ignores case and punctuation, then fuzzy-matches.
- Its own export re-imports: Section/Row/Column/Depth become a custom location.
- Dates: ISO or `Jun 12, 2024`.
- The template needs a logged-in session. **Unverified** whether purchase
  date/price, ratings and notes are read from a spreadsheet.

## VinoCell

The export schema comes from an MIT project,
[urban-buss/cellarbrain](https://github.com/urban-buss/cellarbrain/blob/HEAD/docs/field-mapping.md).

- **Tab-separated, UTF-16 LE**, three files: wines, bottles in stock, bottles gone.
- 47 shared columns:
  `Winery, Name, Producer, Year ("Non vintage"), Price, Currency, Grapes, Country, Region, Subregion, Classification, Category ("Red wine"), Subcategory, Specialty, Sweetness, Effervescence, Volume ("750mL", "Magnum"), Container, Hue, Capsule, Cork, Alcohol ("13.5 %"), Acidity, pH, Sugar, SO2, Ageing type, Ageing months, Winemaking infos, Viticulture, Farming type, Soil, Temperature, Opening type, Opening time, Drink from, Drink until, Optimal from, Optimal until, EAN/UPC, REF, Favorite, Wishlist, Web, Comment, Pairings, Groups`
  - The *Optimal* window is separate from the *Drink* window, so the model
    needs both.
- In-stock rows add:
  `Bottle number, Reference, Cellar, Shelf, Location, Provider, Input date/type/price/currency/comment`.
- Gone rows add:
  `Recipient, Output date, Output type (Drunk/Offered/Removed), Output price/currency/comment`.
- Dates were `DD.MM.YYYY` in that user's files, probably depending on locale.
### Export (observed: 4 files from a test cellar)

- Files: `export-wines`, `export-bottles-stored`, `export-bottles-gone`,
  `export-ratings`.
- Encoding: **UTF-16 LE with BOM, comma-separated, every field quoted, CRLF.**
  The cellarbrain project said tab-separated. Perhaps that depends on version or
  settings, so the decoder should sniff the delimiter.
- The column names match the list above. The ratings file adds
  `Date, Guide, Score, Notes`.
- Values seen:
  - Year `Non vintage`
  - Volume `750mL` / `Magnum`
  - Category `White wine` / `Red wine` / `Rose wine`
  - Sweetness `Brut`
  - Effervescence `Sparkling`
  - Alcohol `12.0 %`
  - `Favorite`/`Wishlist` `No`
  - **Dates `11/28/26`** (US M/D/YY, presumably following the device locale)
  - `Input type` `Market price`
  - `Output type` `Drunk`
- `Location` is `Cellar, Shelf` (`Cellar, Shelf 3`). In the wines file,
  `Location info` lists locations separated by newlines.
- Producer goes in `Winery`; the `Producer` column was empty. A wine *name* can
  contain commas (`Cuvée Exemple, Annata`).
- An untitled wine exports as Winery `New wine` with every other field empty.
  Skip it, with a warning.

### Import (observed: the template is an `.xlsx`, despite being named `.csv`)

- 36 columns, **in a fixed order**: "Respect the exact sorting… Don't add
  columns":
  `Winery/Producer/Chateau, Wine Name, Year, Price, Country, Region, Subregion/Appellation, Classification, Category, Subcategory, Specialty, Sweetness, Effervescence, Varietals, Drink from, Drink until, Apogee from, Apogee until, Temperature, Opening time (min), alcohol, acidity, sugar, ph, Aging time (months), Winemaking, Soil, Viticulture, EAN/UPC, REF, Website, Comment, Bottles Stored - quantity, Bottles Gone - quantity, Tasting, Bottle Volume (mL)`
- The file must be **UTF-8 CSV**, with **at most 500 wines** (rows). Encode
  must split larger cellars into several files.
- Closed vocabularies:
  - **Category:** Red wine, Rose wine, White wine, Spirit, Fermented (others),
    Beer. The template's own demo row says `Red`, which contradicts this, so
    use the instruction's terms.
  - **Subcategory:** Champagne, Crémant, Clairette, Blanquette, Banyuls, Maury,
    Rivesaltes, Pineau des Charentes, Floc de Gascogne, Macvin, Rasteau, Prosecco,
    Lambrusco, Talento, Asti spumante, Fragolino, Franciacorta, Marsala, Sekt,
    Cava, Sherry, Port, Madeira, Vermouth.
  - **Specialty:** Late-harvest grapes, Yellow wine, Noble rot wine,
    Dried-grape wine, Ice wine, Fortified wine, Vin cuit, Natural sweet wine,
    Dessert wine.
  - **Sweetness:** Brut nature, Extra-brut, Brut, Extra-dry, Dry, Semi-dry,
    Sweet, Very sweet.
  - **Effervescence:** Still, Lightly-sparkling, Semi-sparkling, Sparkling.
- Other rules:
  - Country names must be written in full ("United States of America" works;
    "USA" doesn't).
  - Price has no currency, and there's **no currency column**.
  - Volume is in mL.
  - Grapes are comma-separated; don't write "Blend".
  - Don't swap Region and Appellation.
- **Lossy:** there are no locations, purchase dates or per-bottle data.
  Quantities are only stored/gone counts per wine.
- Quirk: the demo row's `alcohol` cell holds `42503`, Excel's date serial for
  13 May. "13.5" was auto-converted to a date in the template itself.

## VaultSomm

A valuation service rather than a cellar log: it prices each bottle from
market comparables, critic scores and condition. Its import page says it
"accepts .csv files from CellarTracker, Vivino, Excel, or Google Sheets" and
auto-detects columns. Its template (observed: `data/vaultsomm/import.csv`,
one example row, UTF-8, no BOM):

```
name,producer,vintage,region,appellation,varietal,format,quantity,purchase_price,purchase_date,drink_from,drink_to,storage_location,notes
```

- Required: wine name, producer, vintage (year), varietal/grape, format
  ("750ml").
- Recommended, for valuation: region ("used for critic score lookup"),
  appellation ("narrows comp comparables"), purchase price and date, drink
  from and to (years), quantity.
- Optional: storage location, notes / tasting notes.
- Example values: `2018`, `750ml`, `6`, `350` (no currency), `2021-03-15`.
- No colour, country, currency, removal or tasting columns.

Read from the web app's public JavaScript (app.vaultsomm.com, 2026-12-04;
code, not documentation, so it may change):

- Import accepts `.csv` only. The parser splits lines before handling
  quotes, so a quoted line break breaks the row.
- Required: name and producer (a row without either is rejected), and
  vintage must be mapped. Blank, `nv`, `n/a`, `non-vintage` mean NV;
  otherwise the leading integer, which must be 1900 to next year or the
  row is rejected.
- Headers are lower-cased and matched against field keys and an alias
  table (e.g. wine/wine name/label → name; winery/domaine → producer;
  year → vintage; grape/grapes/blend → varietal; size/bottle size →
  format; qty/bottles/count → quantity; price/cost → purchase_price;
  drink by → drink_to; location/rack/storage_location → bin; site/storage
  → site; tasting notes/comment → notes). There is no region alias and no
  colour field. CellarTracker's `BeginConsume`/`EndConsume` aren't matched.
- `format` is stored as given (blank → `750ml`); the app's own size list
  is `375ml, 500ml, 750ml, 1.5L, 3L, 6L, 9L, 12L`.
- `purchase_price` drops `$` and `,` and parses a decimal; anything else
  becomes 0 (so `€35` is 0, `1.234,56` is 1.23456). Money is shown in USD.
- `purchase_date` is kept as a string; drink years are integers. Free
  accounts import at most 25 bottles.
- Export: Settings, Data, "Export … as CSV" gives `vaultsomm-cellar.csv`,
  every field quoted, header unquoted:
  `Name,Producer,Vintage,Region,Appellation,Varietal,Format,Quantity,Purchase Price,Current Value,Drink From,Drink To,Storage,Notes`.
  Vintage is a year, `NV` or `Unknown`. Purchase date, site and condition
  aren't exported.

## OENARI

Documented at support.oenari.com (`/import/`, `/import/csv-format/`,
`/export/`; read 2026-12-04). Samples saved in `data/oenari/`.

- Import: `.csv`, `.xls` or `.xlsx` (first sheet only). Headers needn't
  match: the app suggests a mapping. CellarTracker files are auto-detected;
  Vivino and InVinum columns get suggestions.
- Sample header: `Wine name,Producer,Vintage,Color,Country,Region,Subregion,Grape,Quantity,Price,Currency,Purchase date,Store,Bottle size,Drink from,Drink to,Notes`.
  Only the wine name is required. The sample puts appellations (Barolo,
  Pouilly-Fumé) in Subregion and separates grapes with semicolons.
- A `Consumed date` column makes the whole file a consumed import; its
  sample has `Wine name,Producer,Vintage,Color,Country,Region,Quantity,Price,Currency,Consumed date,Notes`.
- Values: Color red, white, rosé, orange, amber (and local words: rouge,
  rosso…); sparkling, dessert, fortified ignored. Size in ml, "75 cl",
  "1,5 l" or a name; blank is 750. Vintage a year or NV. Dates ISO,
  `31.03.2024`, `31-03-2024`, or slashed read month first. Price per
  bottle, "." or "," decimals, symbols allowed; Currency an ISO code, blank
  meaning the app's. Quantity blank is 1; 0 skips the row.
- Export: "basic backup" CSV on all plans, UTF-8 with BOM, every field
  quoted, ISO dates, English headers: wine, producer, vintage, colour,
  country, region, subregion, appellation, classification, grapes,
  quantity, bottle size, purchase price, currency, purchase date, vendor,
  location, drink from, drink to, note (documented lower case; no sample
  export seen). The Excel "full backup" has sheets Cellar, Consumed,
  Tasting Notes and Wishlist; decant doesn't read it.
- No location column in the import, so locations don't come across.

## Saignée

A sign-up-only web app with no public help centre; facts from its
marketing import pages (saignee.com/import/{cellartracker,vivino,excel,…}),
read 2026-12-04. Both templates saved in `data/saignee/`.

- Templates: `/wine-inventory-template.csv` is
  `Wine Name,Producer,Vintage,Region,Varietal,Quantity,Location,Purchase Price,Drinking Window`
  (price a bare number, window `2028-2045`); `/templates/wine-cellar-inventory.csv`
  is `name,producer,vintage,quantity`.
- Only the wine name is required. "Saignée auto-detects the common ones and
  lets you remap any column in one screen". Aliases on /import/excel: Name /
  Wine / Label, Producer / Winery, Vintage / Year, Qty / Bottles. Type is
  described as "Red, white, rosé, or sparkling".
- CellarTracker's CSV needs "no reformatting": Wine, Producer, Vintage,
  Quantity, My Score (personal rating), Tasting Notes (notes),
  Location / Bin. Vivino: Wine name, Winery, Vintage, Count; Your rating
  ignored.
- CSV only, as far as the pages say. Export: "CSV cellar export" on the
  Collector plan, an insurance PDF on Connoisseur (paid plans "launch
  soon"); columns not public.
- decant writes the fuller template plus `Type` and `Notes`, which aren't in
  the template but follow the import pages. Untested against Saignée.

## Oeni

Template observed: `data/oeni/import.xlsx` (Google Sheets export, sheet
"Feuille 1", one example row, 1,000 formatted rows). Import is on the web
app (web.oeni.app, profile, "Import a file"); only Excel is mentioned
anywhere, never CSV (oeni.app/en/faq, read 2026-12-04).

- Header: `Wine name*, Bottle size*, Type*, Cellar*, Quantity*, Appellation/Region*, Winery*, Vintage, Purchase price, Personal notes`.
  Numbers are stored as floats (`2021.0`, `1.0`, `33.5`).
- Bottle size drop-down (row 2 only): Piccolo (20 cl), Fillette (37.5 cl),
  Désirée (50 cl), Clavelin (62 cl), Standard (75 cl), Litron (1 L),
  Magnum (1.5 L), Jéroboam (3 L), Réhoboam (4.5 L), Impériale (5 L),
  Mathusalem (6 L), Salmanazar (9 L), Balthazar (12 L), Nabuchodonosor
  (15 L), Melchior (18 L), Melchisédech (30 L). Oeni's help gives English
  spellings instead (Split 37,5cl, Liter 1L, 5 Liter 5L, …).
- Type drop-down: Red, Rosé, White, Red Sparkling, Rosé Sparkling, White
  Sparkling, Sweet, Fortified; the help adds Orange.
- Export: only "Export for Insurers", a PDF (sample seen 2026-12-07, not
  committed: it holds a real cellar). Titled "Cellar export for insurance",
  it has a summary (bottle count, total purchase price and estimated market
  value), then one table per cellar, headed by the cellar's name ("My
  cellar" by default) with columns `Wine name, Vintage, Qty, Vol., Purchase
  price (USD), Market price (USD)`. Sizes read `75cl`, `1,5L`; a missing
  price is `--`. Each entry has two lines: the first seems to be the
  producer (wrapping when long), the second the wine's name, except when
  the name is the producer's ("Château …") or a grape, which the second
  line then repeats (Simon, from the app, 2026-12-07). A cellar beyond the
  default gets a table of its own. Text is compressed, in Type0 fonts with
  ToUnicode maps, so it can be extracted without OCR.
- decant writes the first part of a bottle's location as its Cellar
  (`Cellar` when there is none), and the most
  specific of appellation, subregion, region and country as
  Appellation/Region. Never imported into Oeni; the workbook was checked
  with openpyxl only.

## Cave

Facts from olibar.github.io/cave/ (home, support, import.html; read
2026-12-07). Free, for iPhone and iPad; no account; iCloud sync.

- Import: Settings > Data > Import CSV reads "your own sheet, a Cave export
  or a CellarTracker list (CSV)". Comma, semicolon or tab; UTF-8 (BOM or
  not), Windows and Mac text. At most 5 MB, 5,000 lines and 1,000 bottles
  a line.
- Columns (case, accents, spaces, `_` and `-` ignored; unknown columns
  ignored): Vintage and Producer (or Wine) required; Cuvee; Colour (Color,
  Type); Appellation (SubRegion); Country; Region; Designation
  (Classification, example "Premier Cru"); Varietal (Grapes); Quantity;
  Size (volume_ml); Price (purchase_price); Store (purchase_place);
  BeginConsume, EndConsume (drink_from, drink_until, keep_until); Cellar
  (Home, Cave, Maison); Rack (Casier); Row (Shelf, Rangee, Rang, Etagere);
  Slot (Position, Emplacement).
- Values: vintage 1800 to 2200, `NV` or `1001`; colour words in several
  languages, a style word (Sparkling, Sweet, Fortified) winning, blank or
  unknown read as red; size a plain number (50 or more is ml, less is
  litres), `75cl`, `1.5L` or a name; price with currency signs ignored,
  `12,50` read as 12.50; rows 0 to 40 or a name; slots 1 to 40. A rack
  whose lines have no row is an area.
- Not imported: notes, ratings, CellarTracker locations and bins, pending
  bottles, photos.
- Export: Settings > Data > Export CSV, one row per bottle, with a bottle
  identifier; columns not published. Re-importing an export skips drunk
  and given-away bottles, so it marks them somehow. decant (and cellarport)
  assume the export has the import's columns; no real export seen.
- Example file saved as `data/cave/cave-example.csv` (fictional wines, 46
  bottles). decant reads and writes it; never imported into Cave itself.

## Cellarion

github.com/jagduvi1/Cellarion (AGPL-3.0; facts only, no code). Formats from
backend/src/services/cellarExport.js, frontend/src/utils/importMappers.js,
importFields.js, config/bottleSizes.js and the Bottle and WineDefinition
models, read 2026-12-07.

- Export ("Export cellar data"): `data.json`, alone or in a zip with the
  user's photos and a README. `{"schema": "cellarion-export@1", "cellars":
  [{"cellarName", "description", "racks": [{name, type, rows, cols, …}],
  "layout", "bottles": [...]}]}`, one item per bottle, capped at 50,000.
- A bottle item: wineName, producer, vintage (year or "NV"), country,
  region, appellation, type (red, white, rosé, sparkling, dessert,
  fortified), colour (red, white, rosé; only for the last three types),
  category ("other" for a drink that isn't wine), grapes (names),
  bottleSize ("750ml"; canonical sizes 187 to 6000 ml), dateAdded, price and
  currency, purchaseDate, purchaseLocation, purchaseUrl, barcode, location
  (free text), notes, drinkFrom, drinkTo, occasion, reservedFor, rating and
  ratingScale ("5", "20", "100"), rackName and rackPosition (an internal
  slot) with rackRow/rackCol for grid racks, openedAt with pours, onOrder,
  and for a bottle that has left: addToHistory, consumedReason (drank,
  gifted, sold, other), consumedAt, consumedNote, consumedRating. Also
  images (paths in the zip), reviews (rating, scale, tasting, createdAt)
  and a sommelier's maturity window (early/peak/late from and until).
- Import: a JSON array of such items, `{bottles: [...]}`, or the export
  object (which "Import a cellar" restores, replacing a cellar of the same
  name); or CSV whose header has wineName, producer and vintage (case
  sensitive), with an optional quantity, and row and col for placement.
  Prices may use a decimal comma.
- decant reads data.json and the CSV, and writes a JSON array for the bottle
  import. Never tried against a Cellarion instance.

## Ploc

Facts from Cellarion (frontend/src/utils/importPloc.js and its test, read
2026-12-07; AGPL, facts only). The test's rows are "trimmed from a real
export sent by a migrating user", in English.

- A set of `;`-separated files joined on `IdVin`, a GUID written in mixed
  case. The names are French (`Vins.csv`, `Caves.csv`, `Achats-Consos.csv`,
  `Producteurs.csv`) whatever the app's language, and users rename them, so
  each is known by its columns.
- Vins.csv, a row per wine: `Wine name;Vintage;Color;Stock;Stock (en
  cave);Producer;Country;Region;Appellation;Grapes;Bottle
  format;Classification;Cuvee;Degree of alcohol;Reference;Tags;Apogee;Service
  temperature;Estimate;Note;Comments;IdVin;IdContact;IdDocument;IdDocumentCouverture`.
  Grapes like `80% Cabernet Sauvignon,18% Merlot`; Apogee `2025/2029`;
  formats seen `Bottle`, `Magnum` and blank; colours `Red`, `White`,
  `Sparkling`, `Sweet`; a blank vintage on a Champagne; wine names with a
  leading space; Estimate a value; Note a score on an unstated scale.
- Caves.csv, a row per slot, empty ones included: `Name;Row;Column;Wine
  name;Vintage;IdVin`. Name is the storage unit's own label.
- Achats-Consos.csv: `Date;Wine name;Vintage;Purchase;Consumption;Unit
  price;Selling price;Currency;Opportunity;Vendor;Comments;IdContact;IdVin`,
  dates `12/03/2024` (day first in the sample), currency a symbol (`£`).
- French headers (`Nom du vin`, `Millésime`, `Ligne`, `Colonne`, `Achat`,
  `Conso`) are Cellarion's guesses, unconfirmed.
- Ploc's import is unknown; decant assumes it takes the same files.
  Never tried against Ploc.

## Ma Cave à Vins

Facts from Cellarion (frontend/src/utils/importMaCave.js and its test, read
2026-12-07; AGPL, facts only). The headers are the app's own; the test's
wines may not be.

- One `;`-separated file, a row per wine. Lines end in CR CR LF; an empty
  cell is `-` (or another dash); a quoted comment may hold line breaks.
- The header is in the app's language. English: `Name;Category;Vintage;
  Country;Region;Sub-Region;Appellation;Winery;Location;Purchase price;
  Market value;Currency;Quantity;Purchase price total;Market value total;
  Capacity;Consumed;Score (/5);Cellaring;Alcohol content;Grape Varieties;
  Food and wine pairings;Comment;Added on;Photo`. German: `Name;Kategorie;
  Jahrgang;Land;Region;Unterregion;Appellation;Winzer / Weingut;Standort;
  Kaufpreis;Marktwert;Währung;Menge;Kaufpreis gesamt;Marktwert gesamt;
  Kapazität;Konsumiert;Bewertung (/5);Lagerung;Alkoholgehalt;Rebsorten;
  Speise- und Weinpaarungen;Kommentar;Hinzufügedatum;Foto`. French: `Nom;
  Catégorie;Millésime;Pays;Région;Sous-Région;Appellation;Vigneron /
  Domaine;Emplacement;Prix d'achat;Valeur marché;Devise;Quantité;Prix
  d'achat total;Valeur marché totale;Capacité;Consommées;Score (/5);Garde;
  Taux d'alcool;Cépages;Accords mets et vins;Commentaire;Date d'ajout;
  Photo`. Cellarion tolerates decomposed accents, `Winzer/Weingut` and a
  curly apostrophe.
- Capacity is in litres with a decimal comma (`0,75`, `1,5`); prices too
  (`8,5`); currency a code or a sign. Dates are day first (`24-09-2026`).
  Score is out of 5. Cellaring is text (`5 Jahre`, `10 ans`).
- Quantity is the bottles held and Consumed a count of bottles drunk, with
  no dates. The name often starts with the producer, and the appellation
  sometimes repeats it.
- Categories seen: `Rot`, `Weiß`, `Schaumwein`, `Rouge`, `Blanc`,
  `Sparkling Rosé`, `Effervescent rosé`; Cellarion knows more words, spirits
  and beer included.
- Whether the app imports this file, or anything, is unknown; decant
  assumes it imports what it exports, and writes the English header.
  Never tried against the app.

## Oeno by Vintec (import source only)

Vintec's about page (vintec.com/en-us/about-us/oeno-by-vintec/) describes
a free app using Vivino's label recognition that imports a registered
cabinet's layout; it mentions no file import or export. The export's
layout comes from Cellarion (frontend/src/utils/importOeno.js and its
test, read 2026-12-07; facts only, AGPL), which says the last exports were
written "before the shutdown".

- One CSV, two sections. Cabinets: `Cabinet ID, Cabinet Label, Cabinet
  Brand, Cabinet Model, Column Index, Shelf Index, Layer Index, Layer ID,
  Disabled Slots, Total Slots, Empty Slots, Cabinet Added Date, Cabinet
  Purchased Date, Unshelved Bottle Count`, one row per layer; Disabled
  Slots is a list such as `"6, 5"`, or `0`. Then a row `User Bottles
  Details` and the bottles: `Bottle ID, Cabinet ID, Column ID, Shelf ID,
  Layer ID, Slot, Bottle Size Liters, Wine Year, Wine Type, Bottle Note,
  Wine Title, Wine Country, Wine Region, Wine Winery, Purchase Cost,
  Purchase Currency, Purchase Date, Opened On, Consumed On`, one per
  bottle, joined to a layer by Layer ID.
- Values: `null` for missing, and for every cabinet field of a bottle not
  in a cabinet; sizes in litres (`0.75`); years, `N.V.`; types like Vivino's
  (`Red Wine`, `White Wine`, `Dessert Wine`); two-letter country codes;
  costs like `900.0` with an ISO currency; ISO dates. A consumed bottle
  has a Consumed On date.
- Two dialects: early files bare, with unescaped quotes (`"Reserve" bottle
  for Dad`, inch marks); the last ones quote every cell and open with a
  title row (`User Cabinets Details With Unshelved Bottle Count`) and rows
  of commas. Notes may span lines.
- A layer is front or back of a sliding shelf (layers 1 and 2), or a row
  stacked on a shelf in cabinets with more; Cellarion infers which.
- decant reads it (`codec/oeno`) into cabinet, column, and a grid of shelf,
  slot and layer; never tried on a real export.

## Sommo

Facts from sommo.app/features/wine-import/,
/resources/switch-wine-cellar-apps/ and
/resources/wine-cellar-inventory-template/ (read 2026-12-04).

- Import: "Files can be .csv or .xlsx, up to 10 MiB, 5,000 rows, 60
  columns and 20 sheets"; every row needs a wine name. "A dedicated preset
  reads CellarTracker's export"; other files go through column mapping,
  done on Sommo's servers, with questions about sizes, currencies and date
  order, and a review of matches. There is no Vivino or Oeni preset.
- The field list its mapping offers is not public.
- Template: `Rack,Position,Wine,Producer,Vintage,Qty,Drink from,Drink by,Cost,Note`
  (downloaded empty). The page's filled example puts `Main / R1C1` as the
  place and "Producer: …; 750 ml; GBP; in stock" in the note.
- Export: "Full export as CSV (zip) or Excel (XLSX) is free on every plan":
  journal, cellar, scans, tastings, labels, rack layouts. Column names not
  published.
- decant writes the template plus Size, Currency, Colour, Style, Country,
  Region, Appellation, Grapes. Untested against Sommo; a sample export
  would let decant read Sommo too.

## Vivino (import source only)

Nothing from Vivino itself documents these; no real file has been seen.
Sources: InVintory's guide
(https://invintory.com/help/importing-exporting/how-to-import-from-vivino/),
OENARI's, and open-source readers (Philmod/vivino-to-cellartracker,
damcoutinho/Vivino_preproc_Tableau, maxlmn/winelib, davideimola/kanpai,
morrifeldman/wine-cellar, jagduvi1/Cellarion), read 2026-12-04.

- Two exports, desktop web only. "Export cellar" (avatar, Cellar, ⋯)
  downloads `Vivino cellar export.csv` at once. The account export
  (Settings, Account Management, "Start an export") arrives later as a zip,
  apparently under `vivino_data/`, holding `cellar.csv`,
  `full_wine_list.csv`, `wishlisted.csv` and `user_prices.csv`.
- Cellar export columns (InVintory's required list; order unknown):
  `Winery, Wine name, Vintage, Country, Wine type, Link to wine, Bottle size, Cellar note, Bin number, Cellar Location, Tag, Purchase Price, Purchase Price Currency, Purchase Date, Purchase Location, Cellar Date`.
  Date formats unknown. decant reads a row as one bottle unless a count
  column is present.
- `full_wine_list.csv`: `Winery,Wine name,Vintage,Region,Country,Regional wine style,Average rating,Scan date,Scan/Review Location,Your rating,Your review,Personal Note,Wine type,Drinking Window,Link to wine,Label image`;
  a 2020 file also had `Wishlisted date`, `Cellar count` and `Wine price`
  (`BRL 116`). One row per scan or rating, so a wine can repeat.
  `wishlisted.csv` is the same plus `Wishlisted date`.
- `cellar.csv`: at least `Winery, Wine name, Vintage, Region, Country, Wine type, Link to wine, User cellar count`.
- `user_prices.csv`: `Link to wine, Vintage, Wine price` (`USD 12.960000038146973`).
  What the prices are isn't known; decant keeps them as an extra.
- Values: ratings 1–5 with decimals; Scan date `YYYY-MM-DD HH:MM:SS`
  (probably UTC); Drinking Window `2030 2040`; Wine type `Red Wine`,
  `White Wine`, `Rosé Wine`, `Sparkling`, `Dessert Wine`, `Fortified Wine`
  (case varies); Link to wine `https://www.vivino.com/wines/<id>`, where the
  ID is a vintage's; reviews may hold mentions as `@[1|649078|Name]`.
  Vintage `8888` seen once, taken as NV (a guess). No bottle sizes in the
  account export. UTF-8, comma-delimited, RFC 4180 quoting.

## Reference projects

| Repo | Licence | Use |
|---|---|---|
| [jagduvi1/Cellarion](https://github.com/jagduvi1/Cellarion) | AGPL-3.0 | Facts only: CellarTracker fixtures and quirks; MaCave, Ploc, Oeno formats |
| [urban-buss/cellarbrain](https://github.com/urban-buss/cellarbrain) | MIT | VinoCell export schema |
| [Philmod/vivino-to-cellartracker](https://github.com/Philmod/vivino-to-cellartracker) | MIT | Vivino export and CellarTracker bulk headers |
| [mathroule/cellartracker](https://github.com/mathroule/cellartracker) | MIT | xlquery client |

There is no open-source InVintory parser, so ours would be the first.

## Open questions

1. CellarTracker: a `Notes` export, for tasting notes. The bottle-level export
   now covers locations and consumption.
2. InVintory: removal reasons other than `Consumed`.
3. VinoCell: which currency does an imported price assume (probably the app
   setting)? Do exports change headers or delimiter with UI language?
4. CellarTracker `UserWine1..8`: confirm that staff accept our chosen order
   with the first manual submission.
