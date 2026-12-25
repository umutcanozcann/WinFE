package main

import "testing"

const ornekNetsh = `
Interface name : Wi-Fi
There are 3 networks currently visible.

SSID 1 : OrnekAg_5GHz_Wi5
    Network type            : Infrastructure
    Authentication          : WPA2-Personal
    Encryption              : CCMP
    BSSID 1                 : 00:11:22:33:44:11
         Signal             : 100%
         Radio type         : 802.11ac
         Band               : 2.4 GHz
         Channel            : 6
         Basic rates (Mbps) : 1 2 5.5 11
    BSSID 2                 : 00:11:22:33:44:11
         Signal             : 92%
         Radio type         : 802.11ac
         Band               : 5 GHz
         Channel            : 40

SSID 2 : Misafir
    Network type            : Infrastructure
    Authentication          : Open
    Encryption              : None
    BSSID 1                 : aa:bb:cc:dd:ee:01
         Signal             : 40%
         Band               : 2.4 GHz
         Channel            : 11

SSID 3 :
    Network type            : Infrastructure
    Authentication          : WPA2-Personal
    BSSID 1                 : aa:bb:cc:dd:ee:02
         Signal             : 99%
         Band               : 5 GHz
         Channel            : 36
`

func TestParseNetworksPerBSSID(t *testing.T) {
	n := parseNetworks(ornekNetsh)
	if len(n) != 3 {
		t.Fatalf("3 erisim noktasi beklenir (gizli SSID haric), %d bulundu: %+v", len(n), n)
	}
	// 5 GHz once gelir
	if n[0].BSSID != "00:11:22:33:44:11" || n[0].Band != "5 GHz" || n[0].Channel != "40" || n[0].Signal != 92 ||
		n[0].SSID != "OrnekAg_5GHz_Wi5" || n[0].Auth != "WPA2-Personal" {
		t.Fatalf("ilk satir yanlis: %+v", n[0])
	}
	if n[1].BSSID != "00:11:22:33:44:11" || n[1].Band != "2.4 GHz" || n[1].Channel != "6" || n[1].Signal != 100 {
		t.Fatalf("ikinci satir yanlis: %+v", n[1])
	}
	if n[2].SSID != "Misafir" || n[2].Auth != "Open" {
		t.Fatalf("ucuncu satir yanlis: %+v", n[2])
	}
}
