package match

import (
	"strings"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

func TestBarcode(t *testing.T) {
	tests := []struct{ in, want, why string }{
		{"0619659173104", "619659173104", "EAN-13 holding a UPC-A"},
		{"619659173104", "619659173104", "the same UPC-A"},
		{"00619659173104", "619659173104", "the same as GTIN-14"},
		{"0763649079409", "763649079409", ""},
		{"4006381333931", "4006381333931", "EAN-13"},
		{"4 006381-333931", "4006381333931", "spaces and dashes"},
		{"96385074", "96385074", "GTIN-8"},
		{"0000096385074", "96385074", "GTIN-8 as EAN-13"},
		{"14006381333938", "14006381333938", "GTIN-14 of a carton is another code"},
		{"9781861972712", "9781861972712", "ISBN"},
		{"0027242888111", "27242888111", "EAN-13 002: an ordinary UPC-A with number system 0"},
		{"027242888111", "27242888111", "the same UPC-A"},
		{"27242888111", "27242888111", "the same with its zero dropped"},

		{"2000000000008", "", "EAN-13 2: made up by the shop"},
		{"2912345678906", "", "EAN-13 29: made up by the shop"},
		{"0212345678909", "", "EAN-13 02: UPC-A number system 2"},
		{"212345678909", "", "the same UPC-A"},
		{"20000004", "", "GTIN-8 2"},
		{"0619659173105", "", "wrong check digit"},
		{"6196591731040", "", "a zero at the wrong end"},
		{"0000000000000", "", "zeros"},
		{"0000000000017", "", "too few digits left"},
		{"1234567890128", "", "example code"},
		{"012345678905", "", "example code"},
		{"9150907", "", "too short"},
		{"400638133393112", "", "too long"},
		{"400638133393X", "", "a letter"},
		{"", "", "empty"},
	}
	for _, tt := range tests {
		got, ok := Barcode(tt.in)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("Barcode(%q) = %q, %v, want %q (%s)", tt.in, got, ok, tt.want, tt.why)
		}
	}
}

func TestSameMPN(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"ST8000VN002", "ST8000VN002", true},
		{"ST8000VN002", "st8000vn002", true},
		{"ST8000VN002", " ST8000 VN002\u00a0", true},
		{"UHP-350-24", "UHP\u2011350\u201324", true},
		{"ST8000VN002", "ST8000VN0022", false},
		{"ST8000VN002", "ST8000VN0", false},
		{"UHP-350-24", "UHP35024", false},
		{"UHP-350-24", "UHP-35-024", false},
		{"UHP-350-24", "UHP-350-24-C", false},
		{"ABC/1", "ABC-1", false},
		{"", "", false},
		{"N/A", "N/A", false},
		{"-", "-", false},
		{"Black", "Black", false},
		{"10", "10", false},
		{"0000", "0000", false},
		{"128GB", "128 gb", false},
		{"500 W", "500 W", false},
		{"10300", "10300", true},
		{"SC1113", "SC1113", true},
	}
	for _, tt := range tests {
		if got := SameMPN(tt.a, tt.b); got != tt.want {
			t.Errorf("SameMPN(%q, %q) = %v", tt.a, tt.b, got)
		}
		if SameMPN(tt.a, tt.b) != SameMPN(tt.b, tt.a) {
			t.Errorf("SameMPN(%q, %q) depends on the order", tt.a, tt.b)
		}
	}
}

func TestSameBrand(t *testing.T) {
	groups := [][]string{
		{"Mean Well", "MEANWELL", "mean-well", "MEAN WELL ENTERPRISES", "Mean Well Enterprises Co., Ltd."},
		{"WD", "Western Digital", "WESTERN DIGITAL CORP.", "WDC"},
		{"SanDisk", "SANDISK", "SanDisk®"},
		{"Seagate", "Seagate Technology", "Seagate Technology LLC"},
		{"HP", "Hewlett-Packard", "HP Inc."},
		{"HPE", "Hewlett Packard Enterprise"},
		{"TP-Link", "TP-LINK Technologies", "tplink"},
		{"Bosch", "Bosch GmbH"},
		{"Lego", "LEGO A/S"},
		{"Samsung", "Samsung Electronics"},
		{"International"},
		{"Kingston"},
		{"Rexel"}, {"Rexon"},
	}
	for i, g := range groups {
		for j, h := range groups {
			for _, a := range g {
				for _, b := range h {
					if got := SameBrand(a, b); got != (i == j) {
						t.Errorf("SameBrand(%q, %q) = %v", a, b, got)
					}
				}
			}
		}
	}
	if SameBrand("", "") || SameBrand("-", "-") {
		t.Error("a missing brand matched")
	}
}

const (
	sandiskEAN  = "0619659173104"
	ironwolfEAN = "0763649079409"
	otherEAN    = "4006381333931"
	shopEAN     = "2000000000008"
)

func TestCompare(t *testing.T) {
	ironwolf := shop.Query{EAN: ironwolfEAN, Brand: "Seagate", MPN: "ST8000VN002", Name: "IRONWOLF 8TB NAS 3.5IN 5400RPM 6GB/S SATA 256MB"}
	sandisk := shop.Query{EAN: sandiskEAN, Brand: "SANDISK", MPN: "SDSQQNR-128G-GN6IA", Name: "SANDISK High Endurance microSD/SD - 100MB/s - 128GB"}
	meanwell := shop.Query{Brand: "mean well", MPN: "uhp-350-24", Name: "power supply ac dc 24v 14 6a"}
	farnell := shop.Query{Brand: "mean well", MPN: "uhp-350-24", Name: "power supply ac dc 24v 14 6a"}
	iphone := shop.Query{Name: "Apple iPhone 15 128GB Black", Brand: "Apple"}

	tests := []struct {
		name   string
		want   shop.Query
		got    shop.Product
		expect Verdict
		reason string // part of it
	}{
		// Rule 1.
		{"same barcode, zeros dropped", sandisk, shop.Product{EAN: "619659173104", Name: "Flash card"}, Same, "barcode"},
		{"same barcode, other mpn", sandisk, shop.Product{EAN: sandiskEAN, Brand: "WD", MPN: "4711-A"}, Same, "barcode"},
		{"same made-up barcode", shop.Query{EAN: shopEAN, Name: "Red chair"}, shop.Product{EAN: shopEAN, Name: "Blue lamp"}, Different, ""},
		{"same invalid barcode", shop.Query{EAN: "123", Name: "Red chair"}, shop.Product{EAN: "123", Name: "Blue lamp"}, Different, ""},

		// Rule 2.
		{"farnell link against a made-up barcode", meanwell, shop.Product{EAN: shopEAN, Brand: "MEAN WELL", MPN: "UHP-350-24", Name: "Mean Well UHP-350-24 strømforsyning 350,4 W"}, Same, "part number"},
		{"farnell's name against the real one at computersalg", shop.Query{Brand: "MEAN WELL", MPN: "UHP-350-24", Name: "Power Supply, AC-DC, 24V, 14.6A"},
			shop.Product{EAN: shopEAN, Brand: "Mean Well", MPN: "UHP-350-24", Name: "MEAN WELL UHP-350-24 AC/DC strømforsyning 350,4 W 25,2 V/DC 14,6 A"}, Same, "part number"},
		{"same mpn, barcodes differ", ironwolf, shop.Product{EAN: "0763649092088", Brand: "Seagate", MPN: "ST8000VN002", Name: "Seagate IronWolf ST8000VN002 8TB"}, Same, "part number"},
		{"same mpn, barcodes and size differ", ironwolf, shop.Product{EAN: otherEAN, Brand: "Seagate", MPN: "ST8000VN002", Name: "Seagate IronWolf 4TB"}, Suggest, "8 TB and 4 TB"},
		{"same mpn, other size", shop.Query{Brand: "Bambu Lab", MPN: "PLA-01", Name: "PLA 1kg"}, shop.Product{Brand: "Bambu Lab", MPN: "PLA-01", Name: "PLA 250g"}, Suggest, "1 kg and 250 g"},
		{"same mpn, other colour, one barcode", shop.Query{EAN: otherEAN, Brand: "Sony", MPN: "WH-1000XM4", Name: "Sony WH-1000XM4 Black"}, shop.Product{Brand: "Sony", MPN: "WH-1000XM4", Name: "Sony WH-1000XM4", Variant: "Silver"}, Suggest, "black and silver"},
		{"a size as mpn", shop.Query{EAN: sandiskEAN, Brand: "SanDisk", MPN: "128GB", Name: "SanDisk High Endurance microSD 128GB"}, shop.Product{EAN: otherEAN, Brand: "SanDisk", MPN: "128 GB", Name: "SanDisk Cruzer Blade USB 128GB"}, Different, "barcodes"},

		// Used goods are at most a suggestion.
		{"refurbished, same barcode", ironwolf, shop.Product{EAN: ironwolfEAN, Name: "Seagate IronWolf 8TB (Refurbished)"}, Suggest, "Same barcode, but one of them is used"},
		{"used, same mpn", ironwolf, shop.Product{Brand: "Seagate", MPN: "ST8000VN002", Name: "Brugt: Seagate IronWolf 8TB"}, Suggest, "part number, but one of them is used"},
		{"used variant", ironwolf, shop.Product{EAN: ironwolfEAN, Name: "Seagate IronWolf 8TB", Variant: "Used: 8 TB"}, Suggest, "used"},
		{"same mpn, brand missing", meanwell, shop.Product{MPN: "UHP-350-24", Name: "UHP-350-24"}, Suggest, "brand"},
		{"same mpn, brands differ", meanwell, shop.Product{Brand: "Traco", MPN: "UHP-350-24", Name: "Power supply"}, Suggest, "Traco"},
		{"same short mpn, brands differ", shop.Query{Brand: "Lego", MPN: "10300", Name: "DeLorean"}, shop.Product{Brand: "Bosch", MPN: "10300", Name: "Drill"}, Different, "brands"},

		// Similar part numbers are not matches.
		{"one digit more", ironwolf, shop.Product{Brand: "Seagate", MPN: "ST8000VN0022", Name: "Seagate IronWolf 8TB NAS 3.5\" 7200RPM SATA 256MB"}, Different, "ST8000VN0022"},
		{"same series, similar name", sandisk, shop.Product{EAN: otherEAN, Brand: "SanDisk", MPN: "SDSQQNR-064G-GN6IA", Name: "SanDisk High Endurance microSD"}, Different, "part numbers"},
		{"unit written oddly, mpn in the name", farnell, shop.Product{Brand: "MEAN WELL", Name: "Mean Well UHP-350-24 strømforsyning 24V 14,6A 350W"}, Suggest, "in the name"},
		{"the same, with the shop's own number", farnell, shop.Product{Brand: "MEAN WELL", MPN: "9150907", Name: "Mean Well UHP-350-24 strømforsyning 24V 14,6A 350W"}, Suggest, "in the name"},
		{"usb versions, mpn in the name", shop.Query{Brand: "SanDisk", MPN: "SDCZ430-128G-G46", Name: "SanDisk Ultra Fit 128GB USB 3.1"}, shop.Product{Brand: "SanDisk", Name: "SanDisk Ultra Fit SDCZ430-128G-G46 128GB USB 3.2"}, Suggest, "in the name"},
		{"mpn before a slash", ironwolf, shop.Product{Brand: "Seagate", Name: "Harddisk ST8000VN002/256MB"}, Suggest, "in the name"},
		{"accessory that names the mpn", shop.Query{Brand: "Sony", MPN: "WH-1000XM4", Name: "Sony WH-1000XM4 Black"}, shop.Product{Name: "Ørepuder til Sony WH-1000XM4 hvid"}, Different, "colour"},
		{"suffix", ironwolf, shop.Product{Brand: "Seagate", MPN: "ST8000VN002-2ZM188", Name: "Seagate IronWolf 8TB"}, Suggest, "longer"},
		{"suffix, other barcode", ironwolf, shop.Product{EAN: otherEAN, Brand: "Seagate", MPN: "ST8000VN002-2ZM188", Name: "Seagate IronWolf 8TB"}, Different, "part numbers"},
		{"separators", meanwell, shop.Product{Brand: "Mean Well", MPN: "UHP35024", Name: "Power supply"}, Suggest, "written"},
		{"other voltage", meanwell, shop.Product{Brand: "Mean Well", MPN: "UHP-350-12", Name: "Mean Well UHP-350-12"}, Different, "part numbers"},

		// Rule 3: search noise.
		{"barcodes and part numbers differ", sandisk, shop.Product{EAN: otherEAN, Brand: "SanDisk", MPN: "ZX-9", Name: "SANDISK High Endurance microSD/SD - 100MB/s - 128GB"}, Different, "barcodes and part numbers"},
		{"other size", shop.Query{Name: "SanDisk High Endurance 128GB"}, shop.Product{Name: "SanDisk High Endurance 64 GB"}, Different, "128 GB and 64 GB"},
		{"other size in the variant", shop.Query{Name: "SanDisk High Endurance 128GB"}, shop.Product{Name: "SanDisk High Endurance", Variant: "256 GB"}, Different, "storage"},
		{"other colour", iphone, shop.Product{Brand: "Apple", Name: "Apple iPhone 15 128 GB Hvid"}, Different, "black and white"},
		{"other generation", iphone, shop.Product{Brand: "Apple", Name: "Apple iPhone 16 128GB Black"}, Different, "iphone 15 and iphone 16"},
		{"other model", shop.Query{Name: "Sony WH-1000XM4 Black"}, shop.Product{Name: "Sony WH-1000XM5 Black"}, Different, "WH-1000XM4 and WH-1000XM5"},
		{"other length", shop.Query{Name: "HDMI cable 1,5 m"}, shop.Product{Name: "HDMI cable 3m"}, Different, "1.5 m and 3 m"},
		{"other pack", shop.Query{Name: "Duracell AA 4-pack"}, shop.Product{Name: "Duracell AA 12 stk"}, Different, "pack size"},
		{"accessory", iphone, shop.Product{Name: "Cover til iPhone 15"}, Different, "little in common"},
		{"other brand", iphone, shop.Product{Brand: "Spigen", Name: "iPhone 15 128GB Black skin"}, Different, "brands"},
		{"unrelated", sandisk, shop.Product{Brand: "SanDisk", Name: "SanDisk Cruzer Blade USB stick"}, Different, ""},
		{"nothing to compare", shop.Query{}, shop.Product{}, Different, "little in common"},

		// Rule 4.
		{"name only", shop.Query{Name: "SanDisk High Endurance 128GB"}, shop.Product{Name: "SanDisk High Endurance - Flash-hukommelseskort (microSDXC til SD-adapter inkluderet) - 128 GB - Class10"}, Suggest, "Similar name"},
		{"danish and english colour", iphone, shop.Product{Brand: "Apple", Name: "Apple iPhone 15 - 128GB - Sort"}, Suggest, "Similar name"},
		{"1 TB is 1024 GB", shop.Query{Name: "Samsung 990 Pro 1TB"}, shop.Product{Name: "Samsung 990 PRO 1024GB"}, Suggest, "Similar name"},
		{"mpn in the name", meanwell, shop.Product{Brand: "Mean Well", Name: "Strømforsyning (UHP-350-24)"}, Suggest, "in the name"},
		{"shop's own number as mpn", iphone, shop.Product{Brand: "Apple", MPN: "9150907", Name: "Apple iPhone 15 128GB Black"}, Suggest, "Similar name"},
		{"shop's own number, mpn in the name", ironwolf, shop.Product{Brand: "Seagate", MPN: "9150907", Name: "Harddisk ST8000VN002"}, Suggest, "in the name"},
		{"shop's own number, other name", ironwolf, shop.Product{Brand: "Seagate", MPN: "9150907", Name: "Seagate Exos 8TB"}, Different, ""},
		{"other barcode, same name", shop.Query{EAN: sandiskEAN, Name: "SanDisk High Endurance 128GB"}, shop.Product{EAN: otherEAN, Name: "SanDisk High Endurance 128GB"}, Suggest, "another barcode"},
		{"other barcode, vague name", shop.Query{EAN: sandiskEAN, Name: "SanDisk High Endurance 128GB"}, shop.Product{EAN: otherEAN, Name: "SanDisk Extreme 128GB"}, Different, "barcodes"},
		{"brand only in the name", shop.Query{Brand: "SanDisk", Name: "SanDisk High Endurance 128GB"}, shop.Product{Brand: "Western Digital", Name: "SanDisk High Endurance 128GB"}, Suggest, "Similar name"},
	}
	for _, tt := range tests {
		got := Compare(tt.want, tt.got)
		if got.Verdict != tt.expect || !strings.Contains(got.Reason, tt.reason) || got.Reason == "" {
			t.Errorf("%s: %s, %q, want %s, %q", tt.name, got.Verdict, got.Reason, tt.expect, tt.reason)
		}
		// Swapping the sides must not change the verdict.
		back := Compare(shop.Query{EAN: tt.got.EAN, Brand: tt.got.Brand, MPN: tt.got.MPN, Name: tt.got.Name + " " + tt.got.Variant},
			shop.Product{EAN: tt.want.EAN, Brand: tt.want.Brand, MPN: tt.want.MPN, Name: tt.want.Name})
		if back.Verdict != got.Verdict {
			t.Errorf("%s: %s, but %s the other way round (%s)", tt.name, got.Verdict, back.Verdict, back.Reason)
		}
	}
}

func TestUsed(t *testing.T) {
	for name, want := range map[string]bool{
		"Used: Disk": true, "Disk (brugt)": true, "Disk - B-vare": true, "DEMO skærm": true, "iPhone, renoveret": true,
		"Disk": false, "Demolition hammer": false, "Unused stamps": false, "": false,
	} {
		if got := Used(name); got != want {
			t.Errorf("Used(%q) = %v", name, got)
		}
	}
}

func TestConflict(t *testing.T) {
	tests := []struct{ a, b, want string }{
		{"IronWolf 8TB 256MB", "IronWolf 8 TB", ""},
		{"PC 16GB 512GB", "PC 16GB 1TB", "different storage: 512 GB and 1 TB"},
		{"PC 16GB/512GB SSD", "PC 512 GB", ""},
		{"UHP-350-24 350W", "UHP-350-24 350,4 W", ""},
		{"Card 100MB/s", "Card max 140 MB/s", ""},
		{"PSU 750W 80 Plus Gold black", "PSU 750W 80+ Gold sort", ""},
		{"PSU 750W 80 Plus Gold", "PSU 750W black", ""},
		{"Skærm 27\"", "Skærm 32 tommer", "different screen size: 27 inch and 32 tommer"},
		{"3-in-1 charger", "charger 6 in", ""},
		{"Router USB 3.0", "Router USB 2.0", "different model: usb 3.0 and usb 2.0"},
		{"Filament 1kg", "Filament 1000 g", ""},
		{"Filament 1kg", "Filament 250g", "different weight: 1 kg and 250 g"},
		{"PSU 24V", "PSU 25,2 V/DC", ""},
		{"PSU 24V", "PSU 28V", "different voltage: 24 V and 28 V"},
		{"Adapter 5V 3A", "Adapter 5V 2A", "different current: 3 A and 2 A"},
		{"Batteri 2000mAh", "Batteri 2,5Ah", "different battery capacity: 2000 mAh and 2.5 Ah"},
	}
	for _, tt := range tests {
		if got := conflict(parseName(tt.a), parseName(tt.b)); got != tt.want {
			t.Errorf("conflict(%q, %q) = %q, want %q", tt.a, tt.b, got, tt.want)
		}
	}
}

func FuzzCompare(f *testing.F) {
	f.Add("0619659173104", "WD", "ST8000VN002", "Disk 8TB", "619659173104", "Western Digital", "ST8000VN002-1", "Disk 4 TB sort")
	f.Add("", "", "", "1.1.1 \" 3,3,3 GB", "", "", "Å-", "İ 5 ẞ")
	f.Fuzz(func(t *testing.T, e1, b1, m1, n1, e2, b2, m2, n2 string) {
		r := Compare(shop.Query{EAN: e1, Brand: b1, MPN: m1, Name: n1}, shop.Product{EAN: e2, Brand: b2, MPN: m2, Name: n2})
		if r.Reason == "" {
			t.Error("no reason")
		}
		if _, real := Barcode(e1); r.Verdict == Same && !real && !SameMPN(m1, m2) {
			t.Errorf("accepted without a shared identifier: %s", r.Reason)
		}
	})
}
