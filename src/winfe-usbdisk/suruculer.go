package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Gomulu surucu paketi: exe yanindaki suruculer\dizin.json, aygit kimligi -> INF yolu eslemesidir
// (derleme sirasinda tools\surucu_dizini.py uretir). Acilista surucusuz aygitlarin kimlikleri
// dizinde aranir ve yalniz eslesen INF'ler drvload ile yuklenir.

type eksikAygit struct {
	Ornek    string   // Instance ID
	Ad       string   // Device Description
	Kimlik   []string // Hardware IDs + Compatible IDs (buyuk harf)
	Yuklenen string   // eslesen INF (varsa)
}

// parseEksikAygitlar: "pnputil /enum-devices /problem /ids" ciktisini ayristirir.
func parseEksikAygitlar(out string) []eksikAygit {
	var list []eksikAygit
	var cur *eksikAygit
	kimlikBolumu := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		k, v, ok := strings.Cut(line, ":")
		key := strings.TrimSpace(k)
		switch {
		case ok && key == "Instance ID":
			list = append(list, eksikAygit{Ornek: strings.TrimSpace(v)})
			cur = &list[len(list)-1]
			kimlikBolumu = false
		case cur == nil:
		case ok && key == "Device Description":
			cur.Ad = strings.TrimSpace(v)
			kimlikBolumu = false
		case ok && (key == "Hardware IDs" || key == "Compatible IDs"):
			kimlikBolumu = true
			if s := strings.TrimSpace(v); s != "" {
				cur.Kimlik = append(cur.Kimlik, strings.ToUpper(s))
			}
		case kimlikBolumu && strings.HasPrefix(line, " ") && strings.Contains(line, `\`) && !strings.Contains(k, " ID"):
			// devam satiri: yalniz kimlik (icinde ':' olabilir, orn. USB\VID_..&MI_00)
			cur.Kimlik = append(cur.Kimlik, strings.ToUpper(strings.TrimSpace(line)))
		case ok:
			kimlikBolumu = false
		}
	}
	return list
}

func eksikAygitlar() []eksikAygit {
	out, _ := run("pnputil.exe", "/enum-devices", "/problem", "/ids")
	return parseEksikAygitlar(out)
}

func surucuKlasoru() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "suruculer")
}

func dizinOku() map[string]string {
	d := map[string]string{}
	b, err := os.ReadFile(filepath.Join(surucuKlasoru(), "dizin.json"))
	if err != nil {
		return d
	}
	json.Unmarshal(b, &d)
	return d
}

// gomuluSuruculeriYukle: surucusuz aygitlara uyan gomulu suruculeri yukler; yuklenen INF sayisini dondurur.
// Bazi suruculer (orn. I2C denetleyicisi) yeni aygitlar ortaya cikardigi icin en cok 3 tur donulur.
func gomuluSuruculeriYukle(logf func(string)) int {
	dizin := dizinOku()
	if len(dizin) == 0 {
		logf("gomulu surucu dizini yok: " + filepath.Join(surucuKlasoru(), "dizin.json"))
		return 0
	}
	yuklendi := map[string]bool{}
	for tur := 0; tur < 3; tur++ {
		yeni := 0
		for _, a := range eksikAygitlar() {
			for _, id := range a.Kimlik {
				inf, ok := dizin[id]
				if !ok || yuklendi[inf] {
					continue
				}
				yuklendi[inf] = true
				yeni++
				out, err := run("drvload.exe", filepath.Join(surucuKlasoru(), inf))
				logf(fmt.Sprintf("surucu: %s (%s) -> %s: %s (hata=%v)", a.Ad, id, inf, lastLine(out), err))
				break
			}
		}
		if yeni == 0 {
			break
		}
	}
	if len(yuklendi) == 0 {
		logf("gomulu paket: surucusuz aygitlara uyan surucu yok")
	}
	return len(yuklendi)
}
