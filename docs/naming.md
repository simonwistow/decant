# Naming

**Decided 2026-11-28:** the Go library is **`decant`**
(`github.com/simonwistow/decant`), and the website is **`cellarport`**.
The table below is kept as the record of what was considered.

## Candidates

Checked 2026-11-27. The domain checks look only for NS records, so "free?" means
there is no DNS delegation. The name could still be registered, parked or
trademarked. Confirm with a registrar before relying on it.

The Go module will be `github.com/simonwistow/<name>`, so GitHub user/org name
clashes don't block us. What matters is search confusion, domains for the
website, and trademarks in the wine trade.

| Name | Go repos with this name | .com | .app | .wine | Notes |
|---|---|---|---|---|---|
| decant | several unrelated (`Cgboal/Decant`: CIDR tool; `kylebshr/decant` 134★: icons; `dosu-ai/decant` 79★: agent metrics) | getdecant.com taken | taken | taken | Nice API (`decant.Import`), but all the obvious domains are gone |
| cellarport | none | free? | free? | free? | "port" = import/export *and* the wine; descriptive |
| corkport | none | free? | free? | free? | Same pun, shorter, less obviously about collections |
| binport | none | free? | free? | free? | A "bin" is a cellar slot; obscure to non-collectors |
| cellarshift | none | free? | free? | free? | Describes moving a cellar between apps |
| cellarmove | none | free? | free? | free? | Plain |
| vinport | none | for sale (Afternic) | taken | — | |
| cellarkit | none | for sale (Afternic) | free? | — | |
| uncork | 2 tiny | — | — | uncork.wine taken | |
| decanter | — | — | — | — | **Avoid**: Decanter is a major wine magazine |
| sommelier | PeggyJV/sommelier 110★ | | | | Avoid: crowded |
| cellarsync | | taken | taken | | |

Possible split: a pleasant library name (`decant`) plus a separate, findable
website name (`cellarport`).
