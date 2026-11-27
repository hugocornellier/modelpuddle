# larder

Order tool for a small online grocery shop. It reads the product catalog,
takes an order (product codes and quantities plus a delivery address),
packs the goods into parcels, prices shipping from the carrier's rate card,
applies promotion codes and prints an invoice.

```text
src/larder/
  money.py      euro amounts (Decimal, rounded to the cent)
  units.py      weights and parcel sizes as written in the catalog
  catalog.py    product list (CSV)
  orders.py     orders, order lines and the order file format
  discounts.py  promotion codes
  tax.py        VAT rates by country
  zones.py      delivery zones and remote-area postcodes
  tiers.py      banded price tables ("up to 2 kg: 4.90")
  rates.py      the carrier rate card (data/rates.txt)
  packing.py    splitting an order into parcels
  shipping.py   pricing the parcels
  invoice.py    invoice totals and the printed invoice
  checkout.py   ties it all together
  cli.py        command line: python -m larder quote ORDER [--catalog FILE]
  data/         default catalog and rate card
```

Example order file:

```text
ship to: DE 10115
code: WELCOME10
2 x TEA-SEN-250
1 x HONEY-ACACIA-500
```
