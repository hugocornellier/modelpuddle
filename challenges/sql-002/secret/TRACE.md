# sql-002 ticket-to-test trace

Ticket sentences (description.md), numbered:

- **T1** "In Toronto, a sale rung up at 9:30 pm on March 3 is listed under March 4."
- **T2** "And when I ask for March 1 to March 7, a sale from late in the evening of March 7 is missing completely."
- **T3** "Each shop's days should follow that shop's own local time, using the UTC offset in its settings: both for
  the day a sale is listed under and for which sales fall inside the dates I ask for."
- **T4** "A sale with several items seems to be counted once per line on the receipt."
- **T5** "Revenue should be what the customer paid for each sale (its total, which already has any discount taken off), counted once per sale."
- **T6** "The Sales column should still be the number of sales, and the Items column the number of items sold
  (quantities added up)."
- **T7** "Voided sales should stay out of the report,"
- **T8** "and every shop should still get a line for every day I ask for, with zeros on days without sales."

All 14 hidden tests are in `secret/tests/grade/test_daily_sales.py`. All of them call
`reports.daily_sales(conn, start, end)`, the function the public tests already show, over a database
built from the locked `schema.sql`. Shop offsets are the setting T3 names (`shops.utc_offset_minutes`):
Lisbon 0, Toronto -300, Osaka +540, Kochi +330. Every sale time in a test has a comment giving its local time.

| Hidden test | What it checks | Enforces |
|---|---|---|
| `test_toronto_evening_sale_stays_on_its_day` (also public) | Toronto 02:30 UTC Mar 4 (9:30 pm Mar 3) is on Mar 3, not Mar 4 | T1, T3 (day listed under) |
| `test_sale_with_several_items_counts_once` (also public) | one 3-line sale: 1 sale, revenue equals its total once | T4, T5, T6 (sales count) |
| `test_late_evening_on_the_last_day_is_included` | Toronto 11:15 pm and 11:59:59 pm Mar 7 are in a Mar 1-7 report on Mar 7; 10 pm Feb 28 is not counted on any day | T2, T3 (which sales fall inside) |
| `test_range_edges_east_of_utc` | Osaka 7 am Mar 1 (22:00 UTC Feb 28) is in on Mar 1; 0:30 am Mar 8 is not counted | T3 (which sales fall inside), for a shop east of UTC |
| `test_days_east_of_utc` | Osaka 11:30 pm Mar 4 on Mar 4; 1 am Mar 5 on Mar 5 | T3 (day listed under) |
| `test_half_hour_offset` | Kochi 11:45 pm Mar 4 on Mar 4; 0:15 am Mar 5 on Mar 5 | T3 ("using the UTC offset in its settings": the offset is minutes, 330) |
| `test_offset_comes_from_the_shop_settings` | with Toronto changed to -240 and Lisbon to +60 in `shops`, a sale at local 0:30 am lands on the new day in both | T3 ("using the UTC offset in its settings": read from the setting, not hardcoded per shop) |
| `test_local_midnight_starts_the_new_day` | 23:59:59 local is the old day, 00:00:00 local the new day, in Toronto and in Lisbon | T3 (local time decides the day) |
| `test_revenue_is_what_the_customer_paid` | a discounted sale counts its total (lines minus discount), plus a second sale | T5 ("its total, which already has any discount taken off"), T6 |
| `test_sales_with_the_same_total_both_count` | two sales with equal totals on one day: 2 sales, both totals added | T5 ("counted once per sale"), T6 |
| `test_items_add_up_quantities` | lines with qty 3, 2 and 1 give 6 items | T6 ("quantities added up") |
| `test_voided_sales_stay_out` | a void sale next to a paid one adds nothing; a day with only a void sale is all zeros | T7, T8 |
| `test_every_shop_gets_every_day` | Mar 2-4 report: exactly one line per shop per day (12), zeros everywhere but the one sale | T8 |
| `test_demo_week_follows_the_rules` | the repo's `seed.sql` week: the whole report equals an independent Python oracle that applies T3, T5, T6, T7 and T8 row by row | T3, T5, T6, T7, T8 |

Things the tests deliberately do not check, because the ticket does not state them: row order, the
`shop_ids` filter, sales without lines, any other report (top, refunds, hours), CLI output and formatting,
and the value types beyond equality (an int or an equal float both pass).
