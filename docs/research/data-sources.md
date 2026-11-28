# Metadata sources

Researched 2026-11-27. The decision for now is **open data only**; paid sources
come later. Lines marked "measured" were checked by querying the source
directly. Lines marked **unverified** need checking.

## Use first

| Source | Licence | What it gives | How to integrate |
|---|---|---|---|
| **LWIN** ([liv-ex.com/lwin](https://www.liv-ex.com/lwin/)) | CC BY 4.0 ([licence](https://www.liv-ex.com/lwin-creative-commons-licence/)) | Canonical wine ID; producer, country/region/sub-region, site, colour, type, designation, classification, first/final vintage. 205k+ wines. No grapes or drinking windows. | Parser and validator in the MIT code. The user downloads the XLSX, or we publish a separate CC BY data module with attribution. |
| **Wikidata** | CC0 | Grape varieties (Q958314, 2,471 items, with VIVC IDs and colour), wineries (Q156362, ~2k: thin), wine regions (Q2140699), AVAs (Q166247), eAmbrosia crosswalk (P9854) | Bulk extracts built offline by a script and embedded. No live per-bottle queries: the API rate-limits (429, measured), WDQS has a 60 s timeout, and the policy requires a descriptive User-Agent. |
| **EU eAmbrosia** ([API](https://webgate.ec.europa.eu/eambrosia-api/)) | CC BY 4.0, assumed (EC default). **Unverified.** | 1,682 wine PDO/PGI entries (measured); unauthenticated paginated JSON with a `modifiedOnFrom` incremental sync | Sync client, plus embedded snapshot |
| **UC Davis AVA** ([data](https://ucdavislibrary.github.io/ava/data.html)) | CC0 | US AVA boundary GeoJSON | Embedded, if we ever need geometry |
| **Own drinking-window rules** | Ours (MIT) | Fallback windows by colour, style, grape, region and tier | Written ourselves, each row citing several references. No open table exists, and published charts are copyrighted. |

### LWIN structure

- LWIN-7 is 6 digits plus a check digit.
- LWIN-11 adds the vintage.
- LWIN-16 adds the bottle size in 5-digit millilitres.
- LWIN-18 adds pack size and bottle size, e.g. `1234567 2012 12 00750`.
- **Unverified:** the exact segment order for 16/18, and the check-digit
  algorithm, which isn't published.
- XLSX columns, from an older third-party copy:
  `LWIN, STATUS (Live/Deleted/Combined), DISPLAY_NAME, PRODUCER_TITLE, PRODUCER_NAME, WINE, COUNTRY, REGION, SUB_REGION, SITE, PARCEL, COLOUR, TYPE, SUB_TYPE, DESIGNATION, CLASSIFICATION, VINTAGE_CONFIG, FIRST_VINTAGE, FINAL_VINTAGE, DATE_ADDED, DATE_UPDATED, REFERENCE`

What LWIN means for the model:

- LWIN-7 identifies a wine regardless of vintage, so wines sharing an LWIN-7
  across vintages form a **vertical**.
- LWIN-11 identifies a specific vintage.

## Use carefully

- **Open Food Facts**: ODbL. Wine coverage is around 12k products, mostly
  supermarket wines, with little vintage or grape data. Its API allows 15
  reads/min and needs a custom User-Agent. Offer it as an opt-in barcode lookup
  at runtime only, with "Data from Open Food Facts (ODbL)" attribution.
  **Never vendor its data**, because share-alike would apply to the shipped file.
- **X-Wines** (100k wines, marked CC0): scraped from the web in 2022, probably
  from Vivino-like sites, so upstream rights are unclear. At most use it as a
  vocabulary reference.
- **VIVC** (grape catalogue): no open licence. Link to it by ID only, using the
  IDs from Wikidata P3904.

## Off the table (for now)

| Source | Why |
|---|---|
| Vivino | No public API; its ToS bans scraping and ML/commercial use of its data |
| Wine-Searcher | Paid trade APIs. Pricing unverified. Candidate for the "paid later" phase |
| CellarTracker data | No public API. Importing a user's *own* export is fine |
| WineBid | No API or reuse terms |
| Liv-ex API | Trade members only, about €540/month |
| Critic scores (Wine Advocate, Jancis Robinson) | Commercial licence needed. Users may store their *own* copies of scores they enter. |
| Kaggle WineEnthusiast | CC BY-NC-SA |

## Open questions

- Does the LWIN download need a form or registration, and how often is it
  refreshed? This is a candidate for an account Simon creates.
- Does eAmbrosia have an explicit dataset licence?
- Legal view on encoding drinking-window ranges as facts.
