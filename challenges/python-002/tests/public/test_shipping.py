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
