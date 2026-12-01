# python-002 test trace

Every grade test, mapped to the ticket sentence it enforces. The grade
suite is `secret/tests/grade/test_shipping.py`; its `Shipping` class is a
byte-for-byte copy of the public suite, so the public tests are traced here
too. No test checks anything the ticket does not state: tests look only at
the shipping charged (`invoice.shipping` as printed), the number of parcels,
and once at the invoice total. They never look at weight values, weight
types, band objects, labels, errors, fragile or remote surcharges, VAT or
promotion codes.

## Ticket sentences

| # | Sentence |
|---|---|
| S1 | Shipping is overcharged when a parcel weighs exactly a band limit. |
| S2 | Our domestic price list says parcels up to 2 kg cost €4.90 and up to 5 kg cost €6.90, but a 2 kg parcel is charged €6.90. |
| S3 | The other limits and the other zones have the same problem. |
| S4 | It also happens when the weight comes from several items: an order of 3.2 kg, 1.1 kg and 700 g is one 5 kg parcel, which should cost €6.90, but it is charged €9.90. |
| S5 | And an order of 9.9 kg, 9.8 kg and 300 g, exactly the 20 kg one parcel can hold, is split into two parcels instead of shipping as one. |
| S6 | A parcel that weighs exactly a limit must get the price of the band that ends at that limit, and an order that weighs exactly 20 kg must ship as one parcel. |
| S7 | Anything heavier than a limit, even by one gram, must still move up to the next band or into a second parcel. |
| S8 | Prices for weights between the limits are correct and must not change. |

The price list the sentences refer to is the shop's own rate card,
`repo/src/larder/data/rates.txt`, which the model can read. The zones used
are DE 10115 (domestic), FR 75001 (eu) and US 10001 (world); none is a
remote area.

## Public tests (also in the grade suite)

| Test | Checks | Sentence |
|---|---|---|
| `Shipping.test_prices_inside_bands` | 1.5 kg is €4.90, 3 kg is €6.90 (domestic) | S8 |
| `Shipping.test_parcel_of_exactly_two_kilograms` | one 2 kg item is €4.90 in 1 parcel | S2, S6 |
| `Shipping.test_heavy_order_is_split_into_parcels` | 12 + 9 + 4 kg (25 kg) ships as 2 parcels, 16 kg + 9 kg, €15.90 + €9.90 = €25.80 | S7 (heavier than 20 kg goes into a second parcel), S8 |
| `Shipping.test_total_is_goods_plus_shipping` | 2 x 1.5 kg: shipping €6.90, invoice total €40.00 + €6.90 = €46.90 | S2/S8: the shipping "charged" is what the invoice adds; a mid-band charge must not change |
| `Shipping.test_eu_prices_inside_bands` | 1.5 kg to FR is €10.50 | S3 (other zones), S8 |

The stub fails only `test_parcel_of_exactly_two_kilograms`, the ticket's
first example (S2).

## Hidden tests

| Test | Checks | Sentence |
|---|---|---|
| `Limits.test_other_domestic_limits` | single items of exactly 5, 10, 20 kg: €6.90, €9.90, €15.90, 1 parcel each | S3 (other limits), S6 |
| `Limits.test_eu_limits` | exactly 1, 2, 5, 10, 20 kg to FR: €8.50, €10.50, €15.90, €21.90, €32.90 | S3 (other zones), S6 |
| `Limits.test_world_limits` | exactly 2, 5, 10, 20 kg to US: €15.00, €27.00, €44.00, €69.00 | S3 (other zones), S6 |
| `Limits.test_ticket_order_of_five_kilograms` | 3.2 kg + 1.1 kg + 700 g: €6.90, 1 parcel | S4 (the ticket's own example) |
| `Limits.test_several_items_reaching_two_kilograms` | 1.3 kg + 400 g + 3 x 100 g domestic: €4.90; 200 g + 2 x 350 g + 1.1 kg to FR: €10.50 | S4 (weight from several items), S6, S3 |
| `Limits.test_ticket_order_of_twenty_kilograms_ships_as_one_parcel` | 9.9 kg + 9.8 kg + 300 g: 1 parcel, €15.90 domestic and €69.00 world | S5 (the ticket's own example), S6, S3 |
| `Limits.test_one_gram_over_a_limit_moves_up` | 2001 g: €6.90; 5001 g: €9.90; 1001 g to FR: €10.50; 3.2 kg + 1.1 kg + 701 g: €9.90 | S7 (next band) |
| `Limits.test_one_gram_over_twenty_kilograms_needs_a_second_parcel` | 9.9 kg + 9.8 kg + 301 g: 2 parcels, 19.7 kg + 301 g = €15.90 + €4.90 = €20.80 | S7 (second parcel), S8 |
| `Limits.test_prices_between_limits_do_not_change` | 1.3, 4.3, 9.9, 19.7 kg domestic; 700 g, 1.3 kg, 3.2 kg to FR; 1.3 kg, 9.9 kg to US | S8 |

## Which wrong fix each hidden test catches

| Patch | Grade | Fails |
|---|---|---|
| stub (no change) | 7/14 | 2 kg single item, other domestic, eu and world limits, both S4 orders, the S5 order |
| `01-bisect-left-only` | 11/14 | `test_ticket_order_of_five_kilograms`, `test_several_items_reaching_two_kilograms`, `test_ticket_order_of_twenty_kilograms_ships_as_one_parcel` |
| `02-round-in-quote` | 12/14 | `test_one_gram_over_a_limit_moves_up` (2001 g priced as 2 kg), `test_ticket_order_of_twenty_kilograms_ships_as_one_parcel` (packer still splits) |
| `03-tolerance-in-bands-only` | 13/14 | `test_ticket_order_of_twenty_kilograms_ships_as_one_parcel` (packer still splits) |
| `04-round-to-ten-grams` | 12/14 | `test_one_gram_over_a_limit_moves_up`, `test_one_gram_over_twenty_kilograms_needs_a_second_parcel` |
| `05-tolerance-one-gram` | 12/14 | `test_one_gram_over_a_limit_moves_up` (2001 g priced as 2 kg), `test_one_gram_over_twenty_kilograms_needs_a_second_parcel` (20.001 kg fits one parcel) |

Every wrong fix passes all 5 public tests.
