package estoque

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "golang.org/x/image/webp"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

const (
	maxPhotoBytes  = 12 << 20
	maxPhotoPixels = 24_000_000
)

var photoExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}

type Capture struct {
	ID            int64      `json:"id"`
	ClientID      string     `json:"client_id"`
	TechnicianID  int64      `json:"technician_id"`
	Technician    string     `json:"technician,omitempty"`
	Status        string     `json:"status"`
	CapturedAt    time.Time  `json:"captured_at"`
	ReceivedAt    time.Time  `json:"received_at"`
	TypedCode     string     `json:"typed_code"`
	BarcodeCode   string     `json:"barcode_code"`
	ServiceOrder  string     `json:"service_order"`
	ReportedModel string     `json:"reported_model"`
	Condition     string     `json:"condition"`
	Accessories   []string   `json:"accessories"`
	TechNotes     string     `json:"tech_notes"`
	ItemID        *int64     `json:"item_id"`
	ReviewIssue   string     `json:"review_issue"`
	ReviewedAt    *time.Time `json:"reviewed_at"`
}

const captureCols = `c.id, c.client_id::text, c.technician_id, coalesce(u.name,''), c.status, c.captured_at, c.received_at, c.typed_code,
	c.barcode_code, c.service_order, c.reported_model, c.condition, c.accessories, c.tech_notes, c.item_id, c.review_issue, c.reviewed_at`

const captureFrom = ` from captures c join users u on u.id = c.technician_id `

func scanCapture(row interface{ Scan(...any) error }) (Capture, error) {
	var c Capture
	err := row.Scan(&c.ID, &c.ClientID, &c.TechnicianID, &c.Technician, &c.Status, &c.CapturedAt, &c.ReceivedAt, &c.TypedCode,
		&c.BarcodeCode, &c.ServiceOrder, &c.ReportedModel, &c.Condition, &c.Accessories, &c.TechNotes, &c.ItemID, &c.ReviewIssue, &c.ReviewedAt)
	if c.Accessories == nil {
		c.Accessories = []string{}
	}
	return c, err
}

// uploadCapture recebe a foto da etiqueta tirada pelo técnico. O envio é
// idempotente pelo client_id gerado no aparelho: repetir devolve o mesmo
// registro, então a fila offline pode reenviar sem medo.
func (a *App) uploadCapture(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	if u.CityID == nil {
		web.BadRequest(w, "Sua conta não tem cidade. Peça ao administrador para definir.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		web.Error(w, http.StatusRequestEntityTooLarge, "muito_grande", "A foto passou de 12 MB. Tire outra com resolução menor.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	f := r.MultipartForm
	val := func(k string, n int) string {
		if v := f.Value[k]; len(v) > 0 {
			return web.Trim(v[0], n)
		}
		return ""
	}
	clientID, err := uuid.Parse(val("client_id", 64))
	if err != nil {
		web.BadRequest(w, "Identificador da foto inválido.")
		return
	}
	capturedAt, err := time.Parse(time.RFC3339, val("captured_at", 64))
	if err != nil || capturedAt.After(time.Now().Add(24*time.Hour)) {
		capturedAt = time.Now()
	}
	files := f.File["foto"]
	if len(files) != 1 {
		web.BadRequest(w, "Envie uma foto.")
		return
	}
	file, err := files[0].Open()
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	file.Close()
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if len(data) == 0 || len(data) > maxPhotoBytes {
		web.Error(w, http.StatusRequestEntityTooLarge, "muito_grande", "A foto precisa ter até 12 MB.")
		return
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if expected := strings.ToLower(val("sha256", 64)); expected != "" && expected != digest {
		web.BadRequest(w, "A foto chegou corrompida. O aplicativo vai tentar de novo.")
		return
	}

	// Repetição do mesmo envio: devolve o registro existente.
	if existing, err := scanCapture(a.DB.QueryRow(r.Context(), `select `+captureCols+captureFrom+
		`where c.technician_id=$1 and c.client_id=$2`, u.ID, clientID)); err == nil {
		web.JSON(w, http.StatusOK, existing)
		return
	} else if !web.IsNoRows(err) {
		web.Internal(w, r, err)
		return
	}

	contentType := http.DetectContentType(data)
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		contentType = "image/webp"
	}
	ext, ok := photoExt[contentType]
	if !ok {
		web.BadRequest(w, "Formato de imagem não aceito. Use JPEG, PNG ou WebP.")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		web.BadRequest(w, "Não foi possível abrir a imagem. Tire a foto de novo.")
		return
	}
	if cfg.Width*cfg.Height > maxPhotoPixels {
		web.BadRequest(w, "A foto tem resolução alta demais (máximo 24 megapixels).")
		return
	}

	rel, err := a.storePhoto(data, ext)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	accessories := []string{}
	for _, s := range strings.Split(val("accessories", 300), ",") {
		if s = strings.TrimSpace(s); s != "" {
			accessories = append(accessories, web.Trim(s, 40))
		}
	}
	var id int64
	err = a.DB.QueryRow(r.Context(), `insert into captures (client_id, technician_id, city_id, photo_path, content_type, sha256, bytes, captured_at,
		typed_code, barcode_code, service_order, reported_model, condition, accessories, tech_notes)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		on conflict (technician_id, client_id) do nothing returning id`,
		clientID, u.ID, u.CityID, rel, contentType, digest, len(data), capturedAt,
		val("typed_code", 128), val("barcode_code", 128), val("service_order", 60), val("reported_model", 80),
		val("condition", 40), accessories, val("notes", 500)).Scan(&id)
	if web.IsNoRows(err) {
		// Outro envio simultâneo da mesma foto ganhou a corrida.
		os.Remove(filepath.Join(a.DataDir, rel))
		existing, err := scanCapture(a.DB.QueryRow(r.Context(), `select `+captureCols+captureFrom+
			`where c.technician_id=$1 and c.client_id=$2`, u.ID, clientID))
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		web.JSON(w, http.StatusOK, existing)
		return
	}
	if err != nil {
		os.Remove(filepath.Join(a.DataDir, rel))
		web.Internal(w, r, err)
		return
	}
	c, err := scanCapture(a.DB.QueryRow(r.Context(), `select `+captureCols+captureFrom+`where c.id=$1`, id))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, c)
}

// storePhoto grava a foto num arquivo temporário e renomeia, para nunca
// deixar um arquivo pela metade com o nome final.
func (a *App) storePhoto(data []byte, ext string) (string, error) {
	now := time.Now()
	dir := filepath.Join("capturas", now.Format("2006"), now.Format("01"))
	if err := os.MkdirAll(filepath.Join(a.DataDir, dir), 0o750); err != nil {
		return "", err
	}
	name := make([]byte, 16)
	rand.Read(name)
	rel := filepath.Join(dir, hex.EncodeToString(name)+ext)
	full := filepath.Join(a.DataDir, rel)
	tmp, err := os.CreateTemp(filepath.Join(a.DataDir, dir), ".upload-*")
	if err != nil {
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	tmp.Close()
	if err := os.Rename(tmp.Name(), full); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return rel, nil
}

// capturePhoto entrega a foto para o próprio técnico, para estoquistas da
// cidade da coleta e para admins.
func (a *App) capturePhoto(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var path, contentType string
	var techID int64
	var cityID *int64
	err := a.DB.QueryRow(r.Context(), `select photo_path, content_type, technician_id, city_id from captures where id=$1`, web.PathID(r)).
		Scan(&path, &contentType, &techID, &cityID)
	if web.IsNoRows(err) {
		web.NotFound(w, "Foto não encontrada.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	allowed := u.IsAdmin() || techID == u.ID || (u.Has("estoquista") && cityID != nil && u.CityID != nil && *cityID == *u.CityID)
	if !allowed {
		web.Forbidden(w, "")
		return
	}
	full := filepath.Join(a.DataDir, filepath.Clean(path))
	f, err := os.Open(full)
	if errors.Is(err, os.ErrNotExist) {
		web.NotFound(w, "O arquivo da foto não foi encontrado no servidor.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, fmt.Sprintf("foto-%d%s", web.PathID(r), filepath.Ext(path)), st.ModTime(), f)
}
