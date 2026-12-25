//go:build e2e

package fakeshops

import "github.com/Marcowich0/Shopcom/internal/shop"

type product struct {
	shop, url   string
	name, brand string
	ean, mpn    string
	image       string
	price       int64 // øre
	later       int64 // the price from the second time it is read, if it changes
	shipping    int64
	stock       shop.Stock
	delivery    string
	variants    []shop.Variant
}

const images = "https://images.example/"

var catalog = []product{
	// The plan: each of these two is cheapest somewhere else, but together they ship
	// free from Computersalg.
	{
		shop: "proshop", url: "https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance/2773177",
		name: "SanDisk High Endurance microSDXC 128GB", brand: "SanDisk", ean: "0619659173104", mpn: "SDSQQNR-128G-GN6IA",
		image: images + "card-ffffff.png", price: 351_00, shipping: 45_00, stock: shop.StockIn, delivery: "1-2 hverdage",
	},
	{
		shop: "computersalg", url: "https://www.computersalg.dk/i/5512345/sandisk-high-endurance",
		name: "SanDisk High Endurance - flashhukommelseskort - 128 GB - microSDXC", brand: "SanDisk", ean: "619659173104", mpn: "SDSQQNR-128G-GN6IA",
		image: images + "card-ffffff.png", price: 292_00, stock: shop.StockIn, delivery: "1-3 hverdage",
	},
	{
		shop: "power", url: "https://www.power.dk/hukommelseskort/sandisk-high-endurance-128gb/p-1124410/",
		name: "SanDisk High Endurance 128 GB microSDXC", brand: "SanDisk", ean: "0619659173104", mpn: "SDSQQNR-128G-GN6IA",
		image: images + "card-ffffff.png", price: 329_00, stock: shop.StockIn, delivery: "2-4 hverdage",
	},
	{
		shop: "power", url: "https://www.power.dk/smart-home/tp-link-tapo-p110/p-1580321/",
		name: "TP-Link Tapo P110 Smart Wi-Fi stikkontakt", brand: "TP-Link", ean: "4897098681275", mpn: "Tapo P110",
		image: images + "plug-e8edf2.png", price: 129_00, stock: shop.StockIn, delivery: "2-4 hverdage",
	},
	{
		shop: "computersalg", url: "https://www.computersalg.dk/i/7734120/tp-link-tapo-p110",
		name: "TP-Link Tapo P110 - smart stik - Wi-Fi", brand: "TP-Link", ean: "4897098681275", mpn: "TAPO P110",
		image: images + "plug-e8edf2.png", price: 139_00, stock: shop.StockIn, delivery: "1-3 hverdage",
	},

	{
		shop: "computersalg", url: "https://www.csmegastore.dk/i/9150907/ironwolf-8tb",
		name: "Seagate IronWolf 8TB NAS 3.5\" 5400RPM SATA 256MB", brand: "Seagate", ean: "8719706020282", mpn: "ST8000VN002",
		image: images + "drive-b9c0c7.png", price: 2843_00, stock: shop.StockIn, delivery: "1-3 hverdage",
	},
	{
		shop: "proshop", url: "https://www.proshop.dk/Harddisk/Seagate-IronWolf-8TB/3230115",
		name: "Seagate IronWolf 8TB 3.5\" NAS HDD", brand: "Seagate", ean: "8719706020282", mpn: "ST8000VN002",
		image: images + "drive-b9c0c7.png", price: 3156_00, shipping: 45_00, stock: shop.StockOut,
	},

	{
		shop: "farnell", url: "https://dk.farnell.com/mean-well/uhp-350-24/power-supply/dp/3002717",
		name: "Mean Well UHP-350-24 Power Supply, AC-DC, 24V, 14.6A", brand: "Mean Well", mpn: "UHP-350-24",
		price: 498_40, shipping: 90_00, stock: shop.StockIn, delivery: "1-2 days",
	},
	{
		shop: "computersalg", url: "https://www.computersalg.dk/i/6690011/mean-well-uhp-350-24",
		name: "MEAN WELL UHP-350-24 strømforsyning 350 W 24 V", brand: "MEAN WELL", ean: "2000000381237", mpn: "UHP-350-24",
		image: images + "supply-c4c8cc.png", price: 653_00, stock: shop.StockIn, delivery: "4-6 hverdage",
	},

	{
		shop: "proshop", url: "https://www.proshop.dk/Mus/Logitech-MX-Master-3S/3080911",
		name: "Logitech MX Master 3S - Graphite", brand: "Logitech", ean: "5099206103726", mpn: "910-006559",
		image: images + "mouse-3b3f45.png", price: 749_00, later: 699_00, shipping: 45_00, stock: shop.StockIn, delivery: "1-2 hverdage",
	},
	{
		shop: "power", url: "https://www.power.dk/mus/logitech-mx-master-3s-graphite/p-1640098/",
		name: "Logitech MX Master 3S trådløs mus (Graphite)", brand: "Logitech", ean: "5099206103726", mpn: "910-006559",
		image: images + "mouse-3b3f45.png", price: 719_00, stock: shop.StockIn, delivery: "2-4 hverdage",
	},

	// No barcode or part number in common, so Marc has to look.
	{
		shop: "avcables", url: "https://www.av-cables.dk/products/usb-c-kabel-2m",
		name: "Anker 543 USB-C til USB-C kabel 1.8 m sort", brand: "Anker",
		image: images + "cable-2b2e33.png", price: 119_00, shipping: 35_00, stock: shop.StockIn, delivery: "1-2 hverdage",
	},
	{
		shop: "power", url: "https://www.power.dk/kabler/anker-543-usb-c-kabel/p-1723344/",
		name: "Anker 543 USB-C til USB-C kabel 1.8 m sort bio-nylon", brand: "Anker", ean: "0194644098537", mpn: "A80E2G11",
		image: images + "cable-2b2e33.png", price: 99_00, stock: shop.StockIn, delivery: "2-4 hverdage",
	},

	{
		shop: "proshop", url: "https://www.proshop.dk/Raspberry-Pi/Raspberry-Pi-5-16GB/3322840",
		name: "Raspberry Pi 5 - 16GB RAM", brand: "Raspberry Pi", ean: "5056561800622", mpn: "SC1113",
		image: images + "board-2f8f57.png", price: 1149_00, shipping: 45_00, stock: shop.StockOut,
	},
	{
		shop: "computersalg", url: "https://www.computersalg.dk/i/9981203/raspberry-pi-5-16gb",
		name: "Raspberry Pi 5 - enkeltkortcomputer - 16 GB", brand: "Raspberry Pi", ean: "5056561800622", mpn: "SC1113",
		image: images + "board-2f8f57.png", price: 1129_00, stock: shop.StockOut,
	},

	{
		shop: "bambulab", url: "https://eu.store.bambulab.com/products/pla-basic-filament",
		name: "PLA Basic", brand: "Bambu Lab", image: images + "spool-f2f2f2.png",
		variants: []shop.Variant{
			roll("41025001", "Jade White (10100) / Refill / 1 kg", "f2f2f2", 21_00, shop.StockIn),
			roll("41025002", "Black (10101) / Refill / 1 kg", "1d1d1f", 21_00, shop.StockIn),
			roll("41025003", "Bambu Green (10501) / Refill / 1 kg", "16b04b", 21_00, shop.StockIn),
			roll("41025004", "Orange (10300) / Refill / 1 kg", "ff6a13", 21_00, shop.StockOut),
			roll("41025005", "Jade White (10100) / Filament with spool / 1 kg", "f2f2f2", 24_15, shop.StockIn),
			roll("41025006", "Cobalt Blue (10604) / Filament with spool / 1 kg", "0056b8", 24_15, shop.StockIn),
		},
	},
	{
		shop: "aliexpress", url: "https://www.aliexpress.com/item/1005009244465273.html",
		name: "HBVCAM OV5640 5MP USB Camera Module Autofocus", image: images + "camera-1f6f8b.png", stock: shop.StockUnknown,
	},
	{
		shop: "web", url: "https://www.let-elektronik.dk/shop/bme280",
		name: "Adafruit BME280 temperatur-, fugt- og tryksensor", brand: "Adafruit", mpn: "2652",
		image: images + "board-243b6b.png", price: 169_00, shipping: 39_00, stock: shop.StockIn, delivery: "1-2 hverdage",
	},
}

func roll(id, name, color string, cents int64, stock shop.Stock) shop.Variant {
	return shop.Variant{ID: id, Name: name, Image: images + "spool-" + color + ".png", Price: &shop.Money{Minor: cents, Currency: "EUR"}, Stock: stock}
}
