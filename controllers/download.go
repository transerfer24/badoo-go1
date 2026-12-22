package controllers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"whales.team/go1/web"
)

/*
Скачивание приложения для Android (как у Iam на wealthbook.app/download):

	GET /download/edating.apk     APK, постоянная ссылка (главная, плашка «Вышло новое обновление»)
	GET /download/version.json    {versionCode, version, url, notes, size, sha256} - что сейчас свежее

Файлы лежат в download/ рядом с бинарником, вне web/: выкладка сайта их не трогает. Кладёт их
mobile/scripts/publish_apk.sh (Badoo/mobile) - сначала APK, потом version.json. Отдаём сами, а не
статикой: ядро .json из web/ не отдаёт, а APK нужен с типом Android-пакета, иначе часть браузеров
качает «неизвестный файл» и телефон не предлагает установить.
*/
type DownloadController struct{ web.Controller }

// DownloadDir - где лежат APK и version.json (относительно рабочей папки приложения).
var DownloadDir = "download"

// ApkInfo - содержимое version.json; nil, если APK ещё не выкладывали.
type ApkInfo struct {
	VersionCode int    `json:"versionCode"`
	Version     string `json:"version"`
	Url         string `json:"url"`
	Notes       string `json:"notes"`
	Size        int64  `json:"size"`
}

// SizeMb - «48 МБ» для кнопки на главной.
func (a *ApkInfo) SizeMb() string {
	return strconv.FormatInt((a.Size+512*1024)/(1024*1024), 10) + " МБ"
}

// CurrentApk читает version.json; если файла или самого APK нет - nil (кнопку на главной не показываем).
func CurrentApk() *ApkInfo {
	b, err := os.ReadFile(filepath.Join(DownloadDir, "version.json"))
	if err != nil {
		return nil
	}
	var a ApkInfo
	if json.Unmarshal(b, &a) != nil || a.VersionCode == 0 {
		return nil
	}
	if _, err := os.Stat(filepath.Join(DownloadDir, "edating.apk")); err != nil {
		return nil
	}
	return &a
}

func (c *DownloadController) ActionApk() error {
	path := filepath.Join(DownloadDir, "edating.apk")
	if _, err := os.Stat(path); err != nil {
		return web.NewHttpError(404, "Приложение ещё не выложено.")
	}
	h := c.Response.Header()
	h.Set("Content-Type", "application/vnd.android.package-archive")
	h.Set("Content-Disposition", `attachment; filename="eDating.apk"`)
	// ссылка идёт с ?v=<номер сборки>: новый номер - новый адрес, поэтому кэшировать можно надолго
	if c.Request.URL.Query().Get("v") != "" {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	return c.File(path)
}

func (c *DownloadController) ActionVersion() error {
	b, err := os.ReadFile(filepath.Join(DownloadDir, "version.json"))
	if err != nil {
		return web.NewHttpError(404, "Приложение ещё не выложено.")
	}
	c.Response.Header().Set("Cache-Control", "no-store")
	c.Response.Header().Set("Expires", time.Unix(0, 0).UTC().Format(time.RFC1123))
	return c.Bytes("application/json; charset=utf-8", b)
}
