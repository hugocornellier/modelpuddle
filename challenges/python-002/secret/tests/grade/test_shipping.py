import unittest

from larder import Address, Catalog, Checkout, Order

CATALOG = """sku,name,price,weight,tax
TEA-1500,Loose tea 1.5 kg,20.00,1.5 kg,reduced
FLOUR-3000,Flour 3 kg,6.00,3 kg,reduced
SUGAR-2000,Sugar 2 kg,4.00,2 kg,reduced
SACK-12,Rice 12 kg,30.00,12 kg,reduced
SACK-9,Oats 9 kg,18.00,9 kg,reduced
SACK-4,Lentils 4 kg,12.00,4 kg,reduced
"""

ADDRESSES = {"domestic": ("DE", "10115"), "eu": ("FR", "75001")}


class Shipping(unittest.TestCase):
    def setUp(self):
        self.checkout = Checkout(Catalog.from_text(CATALOG))

    def expect(self, zone, lines, shipping, parcels):
        invoice = self.checkout.invoice(Order(lines, Address(*ADDRESSES[zone])))
        got = (str(invoice.shipping), len(invoice.parcels))
        if got != (shipping, parcels):
            order = " + ".join("{} x {}".format(quantity, sku) for sku, quantity in lines)
            self.fail("{} shipping for {}: got {} in {} parcel(s), expected {} in {} parcel(s)".format(
                zone, order, got[0], got[1], shipping, parcels))
        return invoice

    def test_prices_inside_bands(self):
        self.expect("domestic", [("TEA-1500", 1)], "€4.90", 1)
        self.expect("domestic", [("FLOUR-3000", 1)], "€6.90", 1)

    def test_parcel_of_exactly_two_kilograms(self):
        self.expect("domestic", [("SUGAR-2000", 1)], "€4.90", 1)

    def test_heavy_order_is_split_into_parcels(self):
        self.expect("domestic", [("SACK-12", 1), ("SACK-9", 1), ("SACK-4", 1)], "€25.80", 2)

    def test_total_is_goods_plus_shipping(self):
        invoice = self.expect("domestic", [("TEA-1500", 2)], "€6.90", 1)
        if str(invoice.total) != "€46.90":
            self.fail("invoice total: got {}, expected €46.90".format(invoice.total))

    def test_eu_prices_inside_bands(self):
        self.expect("eu", [("TEA-1500", 1)], "€10.50", 1)


# Products for the hidden cases, named by weight in grams.
WEIGHTS = "sku,name,price,weight,tax\n" + "".join(
    "W{0},Item {0} g,1.00,{1},reduced\n".format(grams, text)
    for grams, text in (
        (100, "100 g"), (200, "200 g"), (300, "300 g"), (301, "301 g"), (350, "350 g"),
        (400, "400 g"), (700, "700 g"), (701, "701 g"), (1000, "1 kg"), (1001, "1001 g"),
        (1100, "1.1 kg"), (1300, "1.3 kg"), (2000, "2 kg"), (2001, "2001 g"), (3200, "3.2 kg"),
        (5000, "5 kg"), (5001, "5001 g"), (9800, "9.8 kg"), (9900, "9.9 kg"), (10000, "10 kg"),
        (20000, "20 kg"),
    )
)

ADDRESSES["world"] = ("US", "10001")


class Limits(unittest.TestCase):
    expect = Shipping.expect

    def setUp(self):
        self.checkout = Checkout(Catalog.from_text(WEIGHTS))

    def items(self, zone, skus, shipping, parcels):
        return self.expect(zone, [(sku, 1) for sku in skus], shipping, parcels)

    def test_other_domestic_limits(self):
        self.items("domestic", ["W5000"], "€6.90", 1)
        self.items("domestic", ["W10000"], "€9.90", 1)
        self.items("domestic", ["W20000"], "€15.90", 1)

    def test_eu_limits(self):
        self.items("eu", ["W1000"], "€8.50", 1)
        self.items("eu", ["W2000"], "€10.50", 1)
        self.items("eu", ["W5000"], "€15.90", 1)
        self.items("eu", ["W10000"], "€21.90", 1)
        self.items("eu", ["W20000"], "€32.90", 1)

    def test_world_limits(self):
        self.items("world", ["W2000"], "€15.00", 1)
        self.items("world", ["W5000"], "€27.00", 1)
        self.items("world", ["W10000"], "€44.00", 1)
        self.items("world", ["W20000"], "€69.00", 1)

    def test_ticket_order_of_five_kilograms(self):
        self.items("domestic", ["W3200", "W1100", "W700"], "€6.90", 1)

    def test_several_items_reaching_two_kilograms(self):
        self.items("domestic", ["W1300", "W400", "W100", "W100", "W100"], "€4.90", 1)
        self.items("eu", ["W200", "W350", "W350", "W1100"], "€10.50", 1)

    def test_ticket_order_of_twenty_kilograms_ships_as_one_parcel(self):
        self.items("domestic", ["W9900", "W9800", "W300"], "€15.90", 1)
        self.items("world", ["W9900", "W9800", "W300"], "€69.00", 1)

    def test_one_gram_over_a_limit_moves_up(self):
        self.items("domestic", ["W2001"], "€6.90", 1)
        self.items("domestic", ["W5001"], "€9.90", 1)
        self.items("eu", ["W1001"], "€10.50", 1)
        self.items("domestic", ["W3200", "W1100", "W701"], "€9.90", 1)

    def test_one_gram_over_twenty_kilograms_needs_a_second_parcel(self):
        self.items("domestic", ["W9900", "W9800", "W301"], "€20.80", 2)

    def test_prices_between_limits_do_not_change(self):
        self.items("domestic", ["W1300"], "€4.90", 1)
        self.items("domestic", ["W3200", "W1100"], "€6.90", 1)
        self.items("domestic", ["W9900"], "€9.90", 1)
        self.items("domestic", ["W9900", "W9800"], "€15.90", 1)
        self.items("eu", ["W700"], "€8.50", 1)
        self.items("eu", ["W1300"], "€10.50", 1)
        self.items("eu", ["W3200"], "€15.90", 1)
        self.items("world", ["W1300"], "€15.00", 1)
        self.items("world", ["W9900"], "€44.00", 1)
