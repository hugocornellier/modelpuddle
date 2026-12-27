package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"regexp"
	"time"
)

const avatarUploadLimit = 2 << 20

var avatarFilePattern = regexp.MustCompile(`^[0-9a-f]{64}\.png$`)

type avatarView struct {
	Class, Src string
	Custom     bool
}

func avatarDisplay(color int, digest string) avatarView {
	if color < 0 || color > 11 {
		color = 0
	}
	view := avatarView{Class: fmt.Sprintf("avatar-c%d", color), Src: "/static/avatar-mark.svg"}
	if digest != "" {
		view.Src = "/avatars/" + digest + ".png"
		view.Custom = true
	}
	return view
}

func newAvatarColor() (int, error) { return cryptoPick(12) }

func (a *app) avatarMark(w http.ResponseWriter, r *http.Request) {
	serveIcon(w, "static/avatar-mark.svg", "image/svg+xml")
}

func (a *app) avatarImage(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if !avatarFilePattern.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	var pngBytes []byte
	err := a.db.QueryRow("SELECT png FROM avatars WHERE sha256=? LIMIT 1", file[:64]).Scan(&pngBytes)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, 500, "avatar unavailable")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write(pngBytes)
}

func (a *app) avatarUpload(w http.ResponseWriter, r *http.Request) {
	u, ok := a.session(r)
	if !ok {
		fail(w, http.StatusUnauthorized, "sign in required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, avatarUploadLimit)
	if err := r.ParseMultipartForm(avatarUploadLimit); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			a.avatarError(w, r, u, http.StatusRequestEntityTooLarge, "Profile pictures must be at most 2 MB.")
		} else {
			a.avatarError(w, r, u, http.StatusBadRequest, "The profile picture form is invalid.")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
	if !a.checkCSRF(r) {
		a.avatarError(w, r, u, http.StatusForbidden, "The form expired. Please try again.")
		return
	}
	if !a.limitedKey("avatar:"+u.ID, 10, time.Hour) {
		a.avatarError(w, r, u, http.StatusTooManyRequests, "Too many profile picture uploads. Please try again later.")
		return
	}
	files := r.MultipartForm.File["avatar"]
	if len(files) != 1 {
		a.avatarError(w, r, u, http.StatusBadRequest, "Choose one PNG or JPEG profile picture.")
		return
	}
	f, err := files[0].Open()
	if err != nil {
		a.avatarError(w, r, u, http.StatusBadRequest, "The profile picture could not be read.")
		return
	}
	input, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		a.avatarError(w, r, u, http.StatusBadRequest, "The profile picture could not be read.")
		return
	}
	output, err := processAvatar(input)
	if err != nil {
		a.avatarError(w, r, u, http.StatusBadRequest, err.Error())
		return
	}
	digest := sha256.Sum256(output)
	_, err = a.db.Exec("INSERT INTO avatars(user_id,png,sha256,updated_at) VALUES(?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET png=excluded.png,sha256=excluded.sha256,updated_at=excluded.updated_at", u.ID, output, hex.EncodeToString(digest[:]), now())
	if err != nil {
		fail(w, 500, "could not save profile picture")
		return
	}
	http.Redirect(w, r, "/settings?saved=avatar", http.StatusSeeOther)
}

func (a *app) avatarError(w http.ResponseWriter, r *http.Request, u user, status int, message string) {
	a.renderSettingsWithAvatarError(w, r, u, u.Name, "", "", message, status)
}

func (a *app) avatarRemove(w http.ResponseWriter, r *http.Request) {
	u, ok := a.session(r)
	if !ok {
		fail(w, http.StatusUnauthorized, "sign in required")
		return
	}
	if !a.checkCSRF(r) {
		fail(w, http.StatusForbidden, "invalid CSRF token")
		return
	}
	if _, err := a.db.Exec("DELETE FROM avatars WHERE user_id=?", u.ID); err != nil {
		fail(w, 500, "could not remove profile picture")
		return
	}
	http.Redirect(w, r, "/settings?saved=default", http.StatusSeeOther)
}

func processAvatar(input []byte) ([]byte, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(input))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, errors.New("Profile pictures must be PNG or JPEG.")
	}
	if config.Width < 32 || config.Height < 32 || config.Width > 4096 || config.Height > 4096 {
		return nil, errors.New("Profile pictures must be between 32 and 4096 pixels on each side.")
	}
	source, decodedFormat, err := image.Decode(bytes.NewReader(input))
	if err != nil || decodedFormat != format {
		return nil, errors.New("The profile picture could not be decoded.")
	}
	if format == "jpeg" {
		source = orientAvatar(source, jpegOrientation(input))
	}
	result := resizeAvatar(source)
	var out bytes.Buffer
	if err := png.Encode(&out, result); err != nil {
		return nil, errors.New("could not encode profile picture")
	}
	return out.Bytes(), nil
}

func resizeAvatar(source image.Image) *image.NRGBA {
	bounds := source.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	left := bounds.Min.X + (bounds.Dx()-side)/2
	top := bounds.Min.Y + (bounds.Dy()-side)/2
	dest := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	scale := float64(side) / 256
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			var pixel color.NRGBA
			if side < 256 {
				pixel = bilinearAvatar(source, left, top, side, x, y, scale)
			} else {
				pixel = averageAvatar(source, left, top, x, y, scale)
			}
			dest.SetNRGBA(x, y, pixel)
		}
	}
	return dest
}

func bilinearAvatar(source image.Image, left, top, side, x, y int, scale float64) color.NRGBA {
	sX := (float64(x)+0.5)*scale - 0.5
	sY := (float64(y)+0.5)*scale - 0.5
	x0 := max(0, int(math.Floor(sX)))
	y0 := max(0, int(math.Floor(sY)))
	x1 := min(side-1, x0+1)
	y1 := min(side-1, y0+1)
	fx := max(0, min(1, sX-float64(x0)))
	fy := max(0, min(1, sY-float64(y0)))
	pixels := [4]color.NRGBA{
		color.NRGBAModel.Convert(source.At(left+x0, top+y0)).(color.NRGBA),
		color.NRGBAModel.Convert(source.At(left+x1, top+y0)).(color.NRGBA),
		color.NRGBAModel.Convert(source.At(left+x0, top+y1)).(color.NRGBA),
		color.NRGBAModel.Convert(source.At(left+x1, top+y1)).(color.NRGBA),
	}
	weight := [4]float64{(1 - fx) * (1 - fy), fx * (1 - fy), (1 - fx) * fy, fx * fy}
	return weightedAvatar(pixels[:], weight[:])
}

func averageAvatar(source image.Image, left, top, x, y int, scale float64) color.NRGBA {
	xStart, xEnd := float64(x)*scale, float64(x+1)*scale
	yStart, yEnd := float64(y)*scale, float64(y+1)*scale
	var red, green, blue, alpha, total float64
	for sy := int(math.Floor(yStart)); sy < int(math.Ceil(yEnd)); sy++ {
		wy := math.Min(float64(sy+1), yEnd) - math.Max(float64(sy), yStart)
		for sx := int(math.Floor(xStart)); sx < int(math.Ceil(xEnd)); sx++ {
			wx := math.Min(float64(sx+1), xEnd) - math.Max(float64(sx), xStart)
			w := wx * wy
			p := color.NRGBAModel.Convert(source.At(left+sx, top+sy)).(color.NRGBA)
			a := w * float64(p.A) / 255
			red += float64(p.R) * a
			green += float64(p.G) * a
			blue += float64(p.B) * a
			alpha += a
			total += w
		}
	}
	if alpha == 0 || total == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{R: uint8(math.Round(red / alpha)), G: uint8(math.Round(green / alpha)), B: uint8(math.Round(blue / alpha)), A: uint8(math.Round(255 * alpha / total))}
}

func weightedAvatar(pixels []color.NRGBA, weights []float64) color.NRGBA {
	var red, green, blue, alpha float64
	for i, p := range pixels {
		a := weights[i] * float64(p.A) / 255
		red += float64(p.R) * a
		green += float64(p.G) * a
		blue += float64(p.B) * a
		alpha += a
	}
	if alpha == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{R: uint8(math.Round(red / alpha)), G: uint8(math.Round(green / alpha)), B: uint8(math.Round(blue / alpha)), A: uint8(math.Round(alpha * 255))}
}
