package estoque

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Recognizer lê o texto de uma foto de etiqueta. Devolve o TSV do Tesseract.
type Recognizer interface {
	Name() string
	Recognize(ctx context.Context, path string) (string, error)
}

// ErrOCRUnavailable indica que não há mecanismo de OCR instalado.
var ErrOCRUnavailable = errors.New("OCR indisponível")

// Tesseract executa o binário local, sem enviar a foto para fora do servidor.
type Tesseract struct {
	Bin      string
	Language string
	Timeout  time.Duration
}

func (t Tesseract) Name() string { return "tesseract" }

func (t Tesseract) Available() bool {
	_, err := exec.LookPath(t.Bin)
	return err == nil
}

func (t Tesseract) Recognize(ctx context.Context, path string) (string, error) {
	if !t.Available() {
		return "", ErrOCRUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Bin, path, "stdout", "-l", t.Language, "--psm", "11", "tsv")
	cmd.Env = []string{"OMP_THREAD_LIMIT=1"}
	var out, stderr bytes.Buffer
	cmd.Stdout = &limitedWriter{buf: &out, max: 1 << 20}
	cmd.Stderr = &limitedWriter{buf: &stderr, max: 4 << 10}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("tempo esgotado na leitura")
		}
		return "", fmt.Errorf("tesseract: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); room > 0 {
		if len(p) > room {
			l.buf.Write(p[:room])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

// ---------- leitura das etiquetas ----------

// Suggestion é um valor sugerido pelo OCR para a revisão humana.
type Suggestion struct {
	Kind       string   `json:"kind"` // SERIAL, MAC, MODEL, MANUFACTURER
	Label      string   `json:"label"`
	Raw        string   `json:"raw"`
	Value      string   `json:"value"`
	Confidence *float64 `json:"confidence"`
}

const lowConfidence = 0.80

var labelRe = regexp.MustCompile(`(?i)\b((?:WAN\s+|LAN\s+|WI[ -]?FI\s+)?MAC(?:\s+ADDRESS)?|S\s*[/\\I1|l]\s*N|SERIAL(?:\s+(?:NUMBER|NO\.?))?|SN|MODELO?|FABRICANTE|MANUFACTURER)(?:\s*[:=]\s*|\s+|$)`)
var serialRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._/-]{0,127}$`)

type ocrWord struct {
	start, end int
	conf       *float64
}

type ocrLine struct {
	text  string
	words []ocrWord
}

func (l *ocrLine) add(text string, conf *float64) {
	if l.text != "" {
		l.text += " "
	}
	start := len(l.text)
	l.text += text
	l.words = append(l.words, ocrWord{start, len(l.text), conf})
}

func (l *ocrLine) confidence(start, end int) *float64 {
	var min *float64
	for _, w := range l.words {
		if w.end > start && w.start < end {
			if w.conf == nil {
				return nil
			}
			if min == nil || *w.conf < *min {
				v := *w.conf
				min = &v
			}
		}
	}
	return min
}

// ParseLabels transforma o TSV do Tesseract em sugestões (serial, MACs,
// modelo, fabricante) e avisos para a triagem. O código lido no aparelho,
// quando há, é comparado com os MACs.
func ParseLabels(tsv, barcode string) ([]Suggestion, []string, string) {
	var lines []*ocrLine
	currentKey := ""
	var plain []string
	for i, row := range strings.Split(tsv, "\n") {
		if i == 0 {
			continue
		}
		cols := strings.SplitN(row, "\t", 12)
		if len(cols) != 12 || cols[0] != "5" || strings.TrimSpace(cols[11]) == "" {
			continue
		}
		key := strings.Join(cols[:5], "\t")
		if key != currentKey {
			lines = append(lines, &ocrLine{})
			currentKey = key
		}
		var conf *float64
		if v, err := strconv.ParseFloat(cols[10], 64); err == nil && v >= 0 && v <= 100 {
			c := v / 100
			conf = &c
		}
		lines[len(lines)-1].add(strings.TrimSpace(cols[11]), conf)
	}
	for _, l := range lines {
		plain = append(plain, l.text)
	}

	var sugg []Suggestion
	warnings := []string{}
	warn := func(w string) {
		for _, x := range warnings {
			if x == w {
				return
			}
		}
		warnings = append(warnings, w)
	}
	for i, line := range lines {
		matches := labelRe.FindAllStringSubmatchIndex(line.text, -1)
		for mi, m := range matches {
			if len(sugg) >= 32 {
				warn("Muitos valores na etiqueta")
				break
			}
			end := len(line.text)
			if mi+1 < len(matches) {
				end = matches[mi+1][0]
			}
			src, start, raw := line, m[1], line.text[m[1]:end]
			if strings.TrimSpace(raw) == "" && end == len(line.text) && i+1 < len(lines) && !labelRe.MatchString(lines[i+1].text) {
				src, start, raw = lines[i+1], 0, lines[i+1].text
			}
			start += len(raw) - len(strings.TrimLeft(raw, " "))
			raw = strings.TrimSpace(raw)
			// Valores costumam ser a primeira palavra depois do rótulo.
			if f := strings.Fields(raw); len(f) > 0 {
				raw = f[0]
			}
			label := line.text[m[2]:m[3]]
			upper := strings.ToUpper(label)
			var kind, value string
			switch {
			case strings.Contains(upper, "MAC"):
				kind, value = "MAC", NormalizeMAC(raw)
			case upper == "MODELO" || upper == "MODEL":
				kind, value = "MODEL", raw
			case upper == "FABRICANTE" || upper == "MANUFACTURER":
				kind, value = "MANUFACTURER", raw
			default:
				kind = "SERIAL"
				if serialRe.MatchString(raw) {
					value = NormalizeSerial(raw)
				}
			}
			if value == "" {
				warn("Campo ilegível")
				continue
			}
			conf := src.confidence(start, start+len(raw))
			if conf == nil || *conf < lowConfidence {
				warn("Leitura com baixa confiança")
			}
			sugg = append(sugg, Suggestion{Kind: kind, Label: label, Raw: raw, Value: value, Confidence: conf})
		}
	}
	serials, macs := []string{}, []string{}
	for _, s := range sugg {
		switch s.Kind {
		case "SERIAL":
			serials = append(serials, s.Value)
		case "MAC":
			macs = append(macs, s.Value)
		}
	}
	if len(serials) == 0 {
		warn("Serial não encontrado")
	} else {
		for _, s := range serials {
			if s != serials[0] {
				warn("Mais de um serial na etiqueta")
			}
		}
	}
	if len(macs) == 0 {
		warn("MAC não encontrado")
	} else if bm := NormalizeMAC(barcode); bm != "" {
		found := false
		for _, m := range macs {
			found = found || m == bm
		}
		if !found {
			warn("MAC do código de barras diferente da etiqueta")
		}
	}
	return sugg, warnings, strings.Join(plain, "\n")
}

// ---------- worker ----------

// RunOCR consome a fila de coletas pendentes. Cada coleta tem até 3
// tentativas; reservas abandonadas (processo reiniciado) voltam para a fila.
func (a *App) RunOCR(ctx context.Context) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.DB.Exec(ctx, `update captures set status='OCR_PENDENTE', ocr_locked_at=null
			where status='OCR_PROCESSANDO' and ocr_locked_at < now() - interval '2 minutes'`)
		for a.ocrOnce(ctx) {
			if ctx.Err() != nil {
				return
			}
		}
	}
}

func (a *App) ocrOnce(ctx context.Context) bool {
	var id int64
	var path, barcode string
	var attempts int
	err := a.DB.QueryRow(ctx, `update captures set status='OCR_PROCESSANDO', ocr_locked_at=now(), ocr_attempts=ocr_attempts+1
		where id = (select id from captures where status='OCR_PENDENTE' and ocr_next_at <= now()
			order by ocr_next_at, id limit 1 for update skip locked)
		returning id, photo_path, barcode_code, ocr_attempts`).Scan(&id, &path, &barcode, &attempts)
	if err != nil {
		return false
	}
	tsv, err := a.OCR.Recognize(ctx, filepath.Join(a.DataDir, filepath.Clean(path)))
	if err != nil {
		unavailable := errors.Is(err, ErrOCRUnavailable)
		slog.Warn("ocr falhou", "captura", id, "tentativa", attempts, "erro", err)
		a.DB.Exec(ctx, `insert into ocr_results (capture_id, ok, engine, error) values ($1,false,$2,$3)`, id, a.OCR.Name(), err.Error())
		switch {
		case unavailable:
			// Sem OCR no servidor: a revisão é manual, com a foto.
			a.DB.Exec(ctx, `update captures set status='REVISAR', ocr_locked_at=null where id=$1 and status='OCR_PROCESSANDO'`, id)
		case attempts < 3:
			a.DB.Exec(ctx, `update captures set status='OCR_PENDENTE', ocr_locked_at=null, ocr_next_at=now() + $2::interval
				where id=$1 and status='OCR_PROCESSANDO'`, id, fmt.Sprintf("%d seconds", 15*attempts))
		default:
			a.DB.Exec(ctx, `update captures set status='OCR_FALHOU', ocr_locked_at=null where id=$1 and status='OCR_PROCESSANDO'`, id)
		}
		return true
	}
	sugg, warnings, text := ParseLabels(tsv, barcode)
	sj, _ := json.Marshal(sugg)
	wj, _ := json.Marshal(warnings)
	if _, err := a.DB.Exec(ctx, `insert into ocr_results (capture_id, ok, engine, raw_text, suggestions, warnings) values ($1,true,$2,$3,$4,$5)`,
		id, a.OCR.Name(), text, sj, wj); err != nil {
		slog.Error("gravar ocr", "erro", err)
	}
	// Só avança quem ainda está processando: uma decisão humana tomada
	// durante a leitura é preservada.
	a.DB.Exec(ctx, `update captures set status='REVISAR', ocr_locked_at=null where id=$1 and status='OCR_PROCESSANDO'`, id)
	return true
}
