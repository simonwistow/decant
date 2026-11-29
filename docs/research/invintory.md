# InVintory export formats

Observed from a real export, 2026-11 (550 bottles, 309 labels). The source files
live in `data/invintory/`, which is git-ignored because they are personal data.
Test fixtures must be anonymised copies.

InVintory offers two CSV exports: **grouped by bottle** and **grouped by label**.

## Common encoding facts

- UTF-8 **with BOM** (`EF BB BF`), LF line endings, RFC 4180 quoting. Multi-value
  fields are quoted and comma-separated (`"Gamay, Pinot Noir"`).
- Quoted fields can contain embedded newlines. 139 rows have `Personal Notes`
  equal to `"\n"`, so treat whitespace-only values as empty.
- Money is a plain decimal (`55.00`) with no symbol.
- Region spelling is inconsistent about accents: `Rhone`, `Dao`, `Niederosterreich`,
  but `Korčula`.

## Grouped by bottle (one row per physical bottle)

```
Wine Name,Vintage,Wine Type,Grapes,Producer,Country,Region,Cellar or Fridge Name,
Size,Purchase Price,Market Price (USD),Currency,Purchase Date,Source,Source Address,
Personal Notes,Tags,Custom Bottle Location,Section Name,Row,Column,Depth,Added On,
Drink Window Start,Drink Window End,Bottle Code,Barcode,ABV
```

| Column | Observed values / notes |
|---|---|
| Wine Name | Usually starts with the producer (481/550), but not always: `Bodegas Ejemplo` → `Ejemplo Reserva Malbec`. Don't strip the producer from the name naively. |
| Vintage | 4-digit year; **empty for non-vintage** |
| Wine Type | `red, white, rose, sparkling, rose_sparkling, fortified, dessert` |
| Grapes | comma list; unusual names appear, e.g. `Syrah/Shiraz`, `Port Blend` |
| Size | `750ml`, `375ml`, `1500ml` |
| Purchase Price | almost always empty; `0.00` appears (7×) and probably means "unset" |
| Market Price (USD) | always USD, whatever the `Currency` column says |
| Currency | `USD` (only value seen); presumably the purchase-price currency |
| Purchase Date | **`November 22, 2026`** (English long date) |
| Added On | **`2024-07-05 02:18`** (no timezone) |
| Custom Bottle Location | free text: `Top`, `Bottom`, `2nd from top` |
| Section Name / Row / Column / Depth | grid position; empty in this data (no racks configured) |
| Cellar or Fridge Name | top-level location: `Cool Room`, `Tall Fridge`, … |
| Drink Window Start/End | years; always filled (InVintory supplies defaults) |
| Bottle Code | 6-digit, unique per bottle: InVintory's own bottle ID |
| Barcode | 10-digit, unique per bottle, so **not an EAN**. Likely InVintory's sticker barcode. |
| ABV | `13.0%`, sometimes empty |
| Source, Source Address, Personal Notes, Tags | empty in this data |

**No Subregion column**, and no wine/label ID.

## Grouped by label (one row per wine × location × size)

```
Cellar or Fridge Name,Wine Name,Vintage,Wine Type,Grapes,Producer,Country,Region,
Subregion,Size,Quantity,Average Market Price (USD),Total Market Price (USD),
Average Purchase Price (USD),Total Purchase Price (USD),Drink Window,Tags
```

Differences from the by-bottle export:

- Non-vintage is **`N.V.`** here but empty in by-bottle.
- Size is **`1.5L`** here but `1500ml` in by-bottle.
- Drink window is a single field, `2021-2024`.
- It **has `Subregion`** (e.g. `Russian River Valley`), which by-bottle lacks.
- It has no dates, bottle IDs, ABV or location detail beyond the cellar name.

## How the two relate (verified)

By-label is an exact aggregate of by-bottle, keyed by
`(Cellar or Fridge Name, Wine Name, Vintage, Size)`: 309 keys, and the quantities
sum to 550 with zero mismatches. Drink windows agree in every row.

Consequences for the importer:

- By-bottle is the primary source. By-label adds only `Subregion`.
- When given both files, merge on that key to recover the subregion.
- Format detection: the header sets are disjoint enough to fingerprint each
  export separately.
- Neither export contains consumed/removed bottles or tasting notes, so it is
  current inventory only.

## Past bottles exports (observed)

The Past bottles screen offers the same two groupings as the main export.

### Past, grouped by bottle (101 rows)

```
Removal Date,Wine Name,Vintage,Removal Reason,Removal Note,Latest Rating,
Latest Review,Tasting Notes,Wine Type,Grapes,Producer,Country,Region,
Cellar or Fridge Name,Size,Purchase Price,Market Price (USD),Currency,
Purchase Date,Source,Source Address,Personal Notes,Tags,Added On,
Drink Window Start,Drink Window End,Bottle Code,Barcode,ABV
```

- This is the by-bottle header with removal columns placed first. It has **no
  Custom Bottle Location or Section/Row/Column/Depth**, so only the cellar name
  survives removal.
- `Removal Date`: `2026-11-22 23:01`, the same format as `Added On`. Dates range
  from 2021 to 2026.
- `Removal Reason`: only `Consumed` appears in this data. Other values are
  unknown; the in-app choices probably include gifted, sold, spoiled and so on.
  The import template has no reason column, only `Removal date`.
- `Latest Rating` is a **3-level sentiment**: `Liked` / `Loved` / `Disliked`,
  not a number. The model's Rating type has to handle non-numeric scales.
- `Removal Note`, `Latest Review` and `Tasting Notes` are free text, which can
  include blank lines.
- `Bottle Code` **has leading zeros** (`012345`; 11 of 101 rows). Keep IDs as
  strings: spreadsheets strip the zeros.
- Bottle codes don't overlap with the current by-bottle export, so they are
  unique across current and past bottles.

### Past, grouped by label

Byte-identical to the earlier `past-bottles.csv`. It has the by-label header,
and its quantities sum to 101, matching the by-bottle file key for key.

Because the header is identical to the current by-label export, header
fingerprinting can't tell past from current. Detection needs a hint: the
filename, the user choosing, or a by-bottle file alongside it.

## Import template (from the logged-in web app)

```
Vintage,Producer,Wine name,Cellar or fridge name,Size,Quantity,Wine type,Grapes,
Removal date,Source,Purchase Price,Currency,Purchase date,Custom bottle location,
Personal notes
```

- This has more columns than the help page lists: **Source, Purchase Price,
  Purchase date and Personal notes** are importable.
- The example rows use `Red` for wine type, ISO dates (`2024-12-15`), `750ml`,
  and per-row `Currency` (USD, CAD).
- Grid positions are written into `Custom bottle location` as
  `Row:1 Column:1 Depth:1`.
- One row can carry `Quantity` > 1.
- No columns for ABV, drinking window, ratings, region or country. InVintory
  matches the wine against its own database and fills these in itself.

Encode plan:

- one row per (wine, location, purchase) group with a Quantity;
- removed bottles as rows with `Removal date`;
- write UTF-8 CSV.

## Open questions

- What other `Removal Reason` values exist besides `Consumed`?
- What `Currency` applies to when purchase prices are present?
- Is `Barcode` a printable InVintory label code?
