package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Microsoft Update Catalog'dan aygit kimligine gore surucu bulur, indirir, ozetini katalogdaki degerle
// dogrular ve acar. Katalogun resmi API'si yoktur; sayfa yapisi degisirse bu kisim bozulur.

const (
	katalogKok     = "https://www.catalog.update.microsoft.com/"
	katalogMaxBayt = 200 << 20
)

var katalogHTTP *http.Client

// katalogIstemci: WinPE'de sistem kok sertifika deposu bos olabilir; exe yanindaki kokler.pem varsa
// TLS dogrulamasi onunla yapilir (derleme sirasinda inceleme PC'sinin guvenilen koklerinden uretilir).
func katalogIstemci() *http.Client {
	if katalogHTTP != nil {
		return katalogHTTP
	}
	tr := &http.Transport{Proxy: nil, ResponseHeaderTimeout: 40 * time.Second}
	exe, _ := os.Executable()
	if pem, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "kokler.pem")); err == nil {
		pool := x509.NewCertPool()
		if pool.AppendCertsFromPEM(pem) {
			tr.TLSClientConfig = &tls.Config{RootCAs: pool}
		}
	}
	katalogHTTP = &http.Client{Transport: tr, Timeout: 15 * time.Minute}
	return katalogHTTP
}

type katalogSatir struct {
	ID, Baslik, Urun, Tarih, Surum, Boyut string
	Bayt                                  int64
}

var (
	reSatir = regexp.MustCompile(`(?s)<tr id="([0-9a-f-]{36})_R\d+"[^>]*>(.*?)</tr>`)
	reHucre = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
	reEtkt  = regexp.MustCompile(`<[^>]+>`)
	reBosl  = regexp.MustCompile(`\s+`)
	reBoyut = regexp.MustCompile(`([\d.,]+)\s*(KB|MB|GB)`)
	reCab   = regexp.MustCompile(`https?://[^'"]+\.cab`)
	reSha   = regexp.MustCompile(`sha256\s*=\s*'([^']+)'`)
	reHaric = regexp.MustCompile(`ARM|Server|IoT|Holographic|Team`)
	reWin   = regexp.MustCompile(`Windows 1[01]`)
)

func duzMetin(s string) string {
	return strings.TrimSpace(reBosl.ReplaceAllString(html.UnescapeString(reEtkt.ReplaceAllString(s, " ")), " "))
}

func katalogAra(hwid string) ([]katalogSatir, error) {
	resp, err := katalogIstemci().Get(katalogKok + "Search.aspx?q=" + url.QueryEscape(hwid))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var rows []katalogSatir
	for _, m := range reSatir.FindAllStringSubmatch(string(b), -1) {
		var c []string
		for _, h := range reHucre.FindAllStringSubmatch(m[2], -1) {
			c = append(c, duzMetin(h[1]))
		}
		if len(c) < 7 {
			continue
		}
		r := katalogSatir{ID: m[1], Baslik: c[1], Urun: c[2], Surum: c[5]}
		if p := strings.Split(c[4], "/"); len(p) == 3 {
			ay, _ := strconv.Atoi(p[0])
			gun, _ := strconv.Atoi(p[1])
			yil, _ := strconv.Atoi(p[2])
			r.Tarih = fmt.Sprintf("%04d-%02d-%02d", yil, ay, gun)
		}
		if bm := reBoyut.FindStringSubmatch(c[6]); bm != nil {
			f, _ := strconv.ParseFloat(strings.ReplaceAll(bm[1], ",", ""), 64)
			r.Bayt = int64(f * map[string]float64{"KB": 1 << 10, "MB": 1 << 20, "GB": 1 << 30}[bm[2]])
			r.Boyut = bm[0]
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// katalogSec: Windows 10/11 istemci surumleri icin en yeni tarihli satir (ARM/Server/IoT disarida).
func katalogSec(rows []katalogSatir) *katalogSatir {
	var u []katalogSatir
	for _, r := range rows {
		if reWin.MatchString(r.Urun) && !reHaric.MatchString(r.Urun+r.Baslik) {
			u = append(u, r)
		}
	}
	if len(u) == 0 {
		return nil
	}
	sort.SliceStable(u, func(i, j int) bool { return u[i].Tarih > u[j].Tarih })
	return &u[0]
}

func katalogIndirme(id string) (adres, sha string, err error) {
	j, _ := json.Marshal([]map[string]any{{"size": 0, "languages": "", "uidInfo": id, "updateID": id}})
	resp, err := katalogIstemci().PostForm(katalogKok+"DownloadDialog.aspx", url.Values{"updateIDs": {string(j)}})
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	a, s := reCab.FindString(string(b)), reSha.FindStringSubmatch(string(b))
	if a == "" || s == nil {
		return "", "", errors.New("indirme adresi ya da ozet bulunamadi")
	}
	return a, s[1], nil
}

func infMetni(yol string) string {
	b, err := os.ReadFile(yol)
	if err != nil {
		return ""
	}
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		return string(utf16.Decode(u))
	}
	return string(b)
}

var reKimlikSonu = regexp.MustCompile(`^[A-Z0-9_]`)

// infKimlikVar: INF (buyuk harf) kimligi tam bir aygit kimligi olarak iceriyor mu
// (DEV_51E8, DEV_51E80 ile eslesmez; &SUBSYS_ ile devam eden daha ozel kimlikle eslesir).
func infKimlikVar(metinBuyuk, id string) bool {
	for i := 0; i < len(metinBuyuk); {
		k := strings.Index(metinBuyuk[i:], id)
		if k < 0 {
			return false
		}
		son := i + k + len(id)
		if son >= len(metinBuyuk) || !reKimlikSonu.MatchString(metinBuyuk[son:son+1]) {
			return true
		}
		i = son
	}
	return false
}

// klasordeUygunINF: klasorde kimligi iceren ve 64 bit (NTamd64) modeli olan INF'leri dondurur.
func klasordeUygunINF(klasor, hwid string) []string {
	var infs []string
	filepath.Walk(klasor, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && strings.EqualFold(filepath.Ext(p), ".inf") {
			m := strings.ToUpper(infMetni(p))
			if strings.Contains(m, "NTAMD64") && infKimlikVar(m, strings.ToUpper(hwid)) {
				infs = append(infs, p)
			}
		}
		return nil
	})
	return infs
}

// katalogIndir: hwid icin paketi bulur, hedefKlasor altina indirip acar. Donen: acilan klasor, eslesen INF'ler.
func katalogIndir(hwid, hedefKlasor string, logf func(string)) (string, []string, error) {
	rows, err := katalogAra(hwid)
	if err != nil {
		return "", nil, fmt.Errorf("katalog aramasi: %w", err)
	}
	r := katalogSec(rows)
	if r == nil {
		return "", nil, fmt.Errorf("katalogda uygun paket yok (%d sonuc)", len(rows))
	}
	if r.Bayt > katalogMaxBayt {
		return "", nil, fmt.Errorf("paket cok buyuk (%s: %s); atlandi", r.Boyut, r.Baslik)
	}
	logf(fmt.Sprintf("katalog: %s | %s | %s", r.Baslik, r.Tarih, r.Boyut))
	adres, shaB64, err := katalogIndirme(r.ID)
	if err != nil {
		return "", nil, err
	}
	ad := adres[strings.LastIndex(adres, "/")+1:]
	klasor := filepath.Join(hedefKlasor, strings.TrimSuffix(ad, ".cab"))
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return "", nil, err
	}
	cab := filepath.Join(hedefKlasor, ad)
	resp, err := katalogIstemci().Get(adres)
	if err != nil {
		return "", nil, fmt.Errorf("indirme: %w", err)
	}
	defer resp.Body.Close()
	f, err := os.Create(cab)
	if err != nil {
		return "", nil, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, katalogMaxBayt+1))
	f.Close()
	if err != nil {
		os.Remove(cab)
		return "", nil, fmt.Errorf("indirme: %w", err)
	}
	if base64.StdEncoding.EncodeToString(h.Sum(nil)) != shaB64 {
		os.Remove(cab)
		return "", nil, errors.New("indirilen dosyanin ozeti katalogla uyusmuyor; silindi")
	}
	logf(fmt.Sprintf("indirildi: %d bayt, SHA-256 katalogla ayni", n))
	if out, err := run("expand.exe", "-F:*", cab, klasor); err != nil {
		return "", nil, fmt.Errorf("acma basarisiz: %s", lastLine(out))
	}
	os.Remove(cab) // RAM diskte yer acmak icin
	infs := klasordeUygunINF(klasor, hwid)
	if len(infs) == 0 {
		return klasor, nil, errors.New("pakette bu aygit icin 64 bit INF yok")
	}
	return klasor, infs, nil
}
