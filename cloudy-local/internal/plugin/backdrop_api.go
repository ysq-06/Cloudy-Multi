package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/dop251/goja"
)

const (
	maxBackdropShaderBytes = 32 * 1024
	maxWorkshopEntries     = 500
	maxProjectJSONBytes    = 1024 * 1024
	maxManualScanDirs      = 4000
)

// HostBackdropSpec describes a host-validated custom backdrop contributed at runtime.
type HostBackdropSpec struct {
	ID                    string   `json:"id"`
	Targets               []string `json:"targets"`               // "home" | "nowplaying"
	Kind                  string   `json:"kind"`                  // "image" | "video" | "shader"
	Path                  string   `json:"path,omitempty"`        // image/video absolute path within allowed roots
	PreviewPath           string   `json:"previewPath,omitempty"` // optional fallback image/gif for video
	ShaderSource          string   `json:"shaderSource,omitempty"`
	Opacity               float64  `json:"opacity,omitempty"` // [0.05, 1.0], default 0.85
	Dim                   float64  `json:"dim,omitempty"`     // [0.0, 0.9], default 0.2
	FPS                   int      `json:"fps,omitempty"`     // [1, 120], default 24
	Fit                   string   `json:"fit,omitempty"`     // "cover" | "contain", default "cover"
	PauseWhenAudioPaused  bool     `json:"pauseWhenAudioPaused,omitempty"`
	HasOpacity            bool     `json:"-"`
	HasDim                bool     `json:"-"`
}

// VideoFPS returns the plugin's requested rate, with a legacy default for omitted fps.
func (s HostBackdropSpec) VideoFPS() int {
	if s.FPS == 0 {
		return 24
	}
	return min(120, max(1, s.FPS))
}

// WorkshopItem summarizes one Wallpaper Engine workshop item discovered by ScanWorkshopDir.
type WorkshopItem struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Type           string   `json:"type"` // video, web, scene, etc.
	Dir            string   `json:"dir"`
	FilePath       string   `json:"filePath,omitempty"`
	PreviewPath    string   `json:"previewPath,omitempty"`
	ScenePkgPath   string   `json:"scenePkgPath,omitempty"`
	HasScenePkg    bool     `json:"hasScenePkg,omitempty"`
	SceneMediaKind string   `json:"sceneMediaKind,omitempty"` // "video" | "image" | "none"
	SceneWidth     int      `json:"sceneWidth,omitempty"`
	SceneHeight    int      `json:"sceneHeight,omitempty"`
	Tags           []string `json:"tags,omitempty"`
}

// DirectMediaKind returns "video" or "image" for direct Wallpaper Engine video/image items,
// or "" for scene/web/unsupported items.
func (it WorkshopItem) DirectMediaKind() string {
	if it.HasScenePkg || strings.TrimSpace(it.FilePath) == "" {
		return ""
	}
	t := strings.ToLower(strings.TrimSpace(it.Type))
	if t != "" && t != "video" && t != "image" && t != "gif" {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(it.FilePath))
	if ext == ".gif" {
		return "image"
	}
	if allowedVideoExts[ext] {
		return "video"
	}
	if allowedImageExts[ext] {
		return "image"
	}
	return ""
}

// HostBackdrop is implemented by the host UI to render plugin-contributed backdrops safely.
type HostBackdrop struct {
	SetBackdrop          func(pluginID string, spec HostBackdropSpec) error
	ClearBackdrop        func(pluginID, id string)
	ClearPluginBackdrops func(pluginID string)
}

// HostMediaFS exposes read-only allowed directory roots explicitly configured by the user.
type HostMediaFS struct {
	AllowedRoots func(pluginID string) []string
}

var (
	allowedImageExts = map[string]bool{
		".jpg":  true,
		".jpeg": true,
		".jfif": true,
		".png":  true,
		".webp": true,
		".gif":  true,
		".bmp":  true,
		".tif":  true,
		".tiff": true,
	}
	allowedVideoExts = map[string]bool{
		".mp4":  true,
		".m4v":  true,
		".webm": true,
		".mkv":  true,
		".mov":  true,
		".avi":  true,
		".wmv":  true,
		".gif":  true,
	}
)

func cleanAbsPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("path is empty")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("path contains NUL byte")
	}
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return abs, nil
}

func isWithinRoot(target, root string) bool {
	absTarget, err := cleanAbsPath(target)
	if err != nil {
		return false
	}
	absRoot, err := cleanAbsPath(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func ensureInsideAllowedRoots(path string, allowedRoots []string) (string, error) {
	abs, err := cleanAbsPath(path)
	if err != nil {
		return "", err
	}
	if len(allowedRoots) == 0 {
		return "", errors.New("no allowed media roots configured for this plugin")
	}
	for _, root := range allowedRoots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		if isWithinRoot(abs, root) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("path %q is outside user-allowed media directories", path)
}

// ValidateBackdropSpec normalizes and security-validates a plugin backdrop specification.
func ValidateBackdropSpec(spec HostBackdropSpec, allowedRoots []string) (HostBackdropSpec, error) {
	out := spec
	out.ID = strings.TrimSpace(out.ID)
	if out.ID == "" {
		return HostBackdropSpec{}, errors.New("backdrop id is required")
	}
	if len(out.ID) > 64 || strings.ContainsAny(out.ID, "/\\:\r\n\t ") {
		return HostBackdropSpec{}, fmt.Errorf("invalid backdrop id %q", out.ID)
	}

	if len(out.Targets) == 0 {
		return HostBackdropSpec{}, errors.New("backdrop targets must include home or nowplaying")
	}
	normTargets := make([]string, 0, len(out.Targets))
	for _, raw := range out.Targets {
		t := strings.ToLower(strings.TrimSpace(raw))
		switch t {
		case "home", "nowplaying":
			if !slices.Contains(normTargets, t) {
				normTargets = append(normTargets, t)
			}
		default:
			return HostBackdropSpec{}, fmt.Errorf("invalid backdrop target %q (expected home or nowplaying)", raw)
		}
	}
	out.Targets = normTargets

	out.Kind = strings.ToLower(strings.TrimSpace(out.Kind))
	switch out.Kind {
	case "image", "video", "shader", "scene":
	default:
		return HostBackdropSpec{}, fmt.Errorf("invalid backdrop kind %q (expected image, video, scene, or shader)", spec.Kind)
	}

	if !out.HasOpacity && out.Opacity == 0 {
		out.Opacity = 0.85
	}
	if out.Opacity < 0.05 {
		out.Opacity = 0.05
	}
	if out.Opacity > 1.0 {
		out.Opacity = 1.0
	}

	if !out.HasDim && out.Dim == 0 {
		out.Dim = 0.2
	}
	if out.Dim < 0 {
		out.Dim = 0
	}
	if out.Dim > 0.9 {
		out.Dim = 0.9
	}

	out.FPS = out.VideoFPS()

	out.Fit = strings.ToLower(strings.TrimSpace(out.Fit))
	switch out.Fit {
	case "", "cover":
		out.Fit = "cover"
	case "contain":
	default:
		return HostBackdropSpec{}, fmt.Errorf("invalid backdrop fit %q (expected cover or contain)", spec.Fit)
	}

	switch out.Kind {
	case "shader":
		if strings.TrimSpace(out.ShaderSource) == "" {
			return HostBackdropSpec{}, errors.New("shaderSource is required for shader backdrop")
		}
		if len(out.ShaderSource) > maxBackdropShaderBytes {
			return HostBackdropSpec{}, fmt.Errorf("shaderSource exceeds %d bytes limit", maxBackdropShaderBytes)
		}
		out.Path = ""
		out.PreviewPath = ""
	case "image":
		abs, err := ensureInsideAllowedRoots(out.Path, allowedRoots)
		if err != nil {
			return HostBackdropSpec{}, err
		}
		ext := strings.ToLower(filepath.Ext(abs))
		if !allowedImageExts[ext] {
			return HostBackdropSpec{}, fmt.Errorf("unsupported image extension %q", ext)
		}
		out.Path = abs
		out.ShaderSource = ""
		out.PreviewPath = ""
	case "scene":
		abs, err := ensureInsideAllowedRoots(out.Path, allowedRoots)
		if err != nil {
			return HostBackdropSpec{}, err
		}
		ext := strings.ToLower(filepath.Ext(abs))
		if ext != ".pkg" && ext != ".pak" {
			return HostBackdropSpec{}, fmt.Errorf("unsupported scene package extension %q", ext)
		}
		if !isValidPKGVFile(abs) {
			return HostBackdropSpec{}, fmt.Errorf("file %q is not a valid PKGV scene package", filepath.Base(abs))
		}
		out.Path = abs
		out.ShaderSource = ""
		if strings.TrimSpace(out.PreviewPath) != "" {
			pAbs, err := ensureInsideAllowedRoots(out.PreviewPath, allowedRoots)
			if err != nil {
				return HostBackdropSpec{}, err
			}
			pExt := strings.ToLower(filepath.Ext(pAbs))
			if !allowedImageExts[pExt] {
				return HostBackdropSpec{}, fmt.Errorf("unsupported preview image extension %q", pExt)
			}
			out.PreviewPath = pAbs
		}
	case "video":
		abs, err := ensureInsideAllowedRoots(out.Path, allowedRoots)
		if err != nil {
			return HostBackdropSpec{}, err
		}
		ext := strings.ToLower(filepath.Ext(abs))
		if !allowedVideoExts[ext] {
			return HostBackdropSpec{}, fmt.Errorf("unsupported video extension %q", ext)
		}
		out.Path = abs
		out.ShaderSource = ""
		if strings.TrimSpace(out.PreviewPath) != "" {
			pAbs, err := ensureInsideAllowedRoots(out.PreviewPath, allowedRoots)
			if err != nil {
				return HostBackdropSpec{}, err
			}
			pExt := strings.ToLower(filepath.Ext(pAbs))
			if !allowedImageExts[pExt] {
				return HostBackdropSpec{}, fmt.Errorf("unsupported preview image extension %q", pExt)
			}
			out.PreviewPath = pAbs
		}
	}
	return out, nil
}

type workshopProjectJSON struct {
	Title   string   `json:"title"`
	Type    string   `json:"type"`
	File    string   `json:"file"`
	Preview string   `json:"preview"`
	Cover   string   `json:"cover"`
	Poster  string   `json:"poster"`
	Tags    []string `json:"tags"`
}

func firstExistingProjectFile(itemDir string, candidates []string, allowedExts map[string]bool) string {
	for _, rel := range candidates {
		if strings.TrimSpace(rel) == "" {
			continue
		}
		p := resolveItemRelativeFile(itemDir, rel)
		if p == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		if len(allowedExts) > 0 && !allowedExts[ext] {
			continue
		}
		return p
	}
	return ""
}

func discoverWorkshopProjectDirs(absRoot string) []string {
	// 1. Single project directory directly containing project.json.
	if fi, err := os.Stat(filepath.Join(absRoot, "project.json")); err == nil && !fi.IsDir() {
		return []string{absRoot}
	}

	// 2. Known Steam containers when user points at a Steam root.
	containers := []string{
		filepath.Join(absRoot, "steamapps", "workshop", "content", "431960"),
		filepath.Join(absRoot, "steamapps", "common", "wallpaper_engine", "projects", "myprojects"),
	}
	var known []string
	for _, cont := range containers {
		ents, err := os.ReadDir(cont)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			pdir := filepath.Join(cont, e.Name())
			if fi, err := os.Stat(filepath.Join(pdir, "project.json")); err == nil && !fi.IsDir() {
				known = append(known, pdir)
			}
		}
	}
	if len(known) > 0 {
		return known
	}

	// 3. Direct subdirectories + bounded depth-2 scan (matching Mineradio-paused manualProjectDirectories).
	type qItem struct {
		dir   string
		depth int
	}
	queue := []qItem{{dir: absRoot, depth: 0}}
	var out []string
	visited := 0
	for len(queue) > 0 && visited < maxManualScanDirs && len(out) < maxWorkshopEntries {
		cur := queue[0]
		queue = queue[1:]
		ents, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		visited += len(ents)
		for _, e := range ents {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") {
				continue
			}
			low := strings.ToLower(name)
			if low == "node_modules" || low == "cache" || low == "temp" || low == "tmp" {
				continue
			}
			child := filepath.Join(cur.dir, name)
			if !isWithinRoot(child, absRoot) {
				continue
			}
			if fi, err := os.Stat(filepath.Join(child, "project.json")); err == nil && !fi.IsDir() {
				out = append(out, child)
			} else if cur.depth < 2 {
				queue = append(queue, qItem{dir: child, depth: cur.depth + 1})
			}
			if visited >= maxManualScanDirs || len(out) >= maxWorkshopEntries {
				break
			}
		}
	}
	return out
}

func resolveItemRelativeFile(itemDir, rel string) string {
	rel = strings.TrimSpace(rel)
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return ""
	}
	cleaned := filepath.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return ""
	}
	candidate := filepath.Join(itemDir, cleaned)
	if !isWithinRoot(candidate, itemDir) {
		return ""
	}
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() {
		return ""
	}
	abs, err := cleanAbsPath(candidate)
	if err != nil {
		return ""
	}
	return abs
}

var pkgvHeaderRegexp = regexp.MustCompile(`^PKGV[0-9]{4}$`)

// isValidPKGVFile checks whether path begins with a Wallpaper Engine PKGV signature
// (either directly at offset 0 or after a 4-byte length prefix at offset 4).
func isValidPKGVFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [16]byte
	n, err := f.Read(buf[:])
	if err != nil || n < 8 {
		return false
	}
	if pkgvHeaderRegexp.Match(buf[:8]) {
		return true
	}
	if n >= 12 && pkgvHeaderRegexp.Match(buf[4:12]) {
		return true
	}
	return false
}

// ScanWorkshopDir discovers Wallpaper Engine project.json entries under rootDir
// using Mineradio-paused's recognition rules (BOM stripping, fallback preview/cover names,
// PKGV scene.pkg/scene.pak validation, and bounded nested scanning) while strictly
// enforcing allowedRoots and rejecting path escapes.
func ScanWorkshopDir(rootDir string, allowedRoots []string) ([]WorkshopItem, error) {
	absRoot, err := ensureInsideAllowedRoots(rootDir, allowedRoots)
	if err != nil {
		return nil, err
	}
	projectDirs := discoverWorkshopProjectDirs(absRoot)
	out := make([]WorkshopItem, 0, min(len(projectDirs), 32))
	for _, itemDir := range projectDirs {
		if len(out) >= maxWorkshopEntries {
			break
		}
		if !isWithinRoot(itemDir, absRoot) {
			continue
		}
		pjPath := filepath.Join(itemDir, "project.json")
		if !isWithinRoot(pjPath, itemDir) {
			continue
		}
		fi, err := os.Stat(pjPath)
		if err != nil || fi.IsDir() || fi.Size() <= 0 || fi.Size() > maxProjectJSONBytes {
			continue
		}
		b, err := os.ReadFile(pjPath)
		if err != nil {
			continue
		}
		b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
		var pj workshopProjectJSON
		if err := json.Unmarshal(b, &pj); err != nil {
			continue
		}
		var rawMap map[string]any
		_ = json.Unmarshal(b, &rawMap)

		dirBase := filepath.Base(itemDir)
		itemID := deriveWEWorkshopID(rawMap, dirBase)
		title := strings.TrimSpace(pj.Title)
		if title == "" {
			title = dirBase
		}
		projType := strings.ToLower(strings.TrimSpace(pj.Type))
		directExt := strings.ToLower(filepath.Ext(pj.File))
		inferredMedia := ""
		if directExt == ".gif" {
			inferredMedia = "image"
		} else if allowedVideoExts[directExt] {
			inferredMedia = "video"
		} else if allowedImageExts[directExt] {
			inferredMedia = "image"
		}
		if projType == "" && inferredMedia != "" {
			projType = inferredMedia
		}

		allowDirect := projType == "video" || projType == "image" || projType == "gif" || (projType == "" && inferredMedia != "")
		filePath := ""
		if allowDirect {
			filePath = resolveItemRelativeFile(itemDir, pj.File)
		}

		var scenePkgPath string
		hasScenePkg := false
		if projType == "scene" || directExt == ".pkg" || directExt == ".pak" {
			sceneExts := map[string]bool{".pkg": true, ".pak": true}
			cand := firstExistingProjectFile(itemDir, []string{
				pj.File,
				"scene.pkg",
				"scene.pak",
			}, sceneExts)
			if cand != "" && isValidPKGVFile(cand) {
				scenePkgPath = cand
				hasScenePkg = true
			}
		}

		previewPath := firstExistingProjectFile(itemDir, []string{
			pj.Preview,
			pj.Cover,
			pj.Poster,
			"preview.jpg", "preview.jpeg", "preview.png", "preview.webp", "preview.gif",
			"cover.jpg", "cover.png", "cover.webp", "cover.gif",
		}, allowedImageExts)

		// Skip expensive scene.pkg probing during discovery; callers currently focus on direct image/video items.
		out = append(out, WorkshopItem{
			ID:           itemID,
			Title:        title,
			Type:         projType,
			Dir:          itemDir,
			FilePath:     filePath,
			PreviewPath:  previewPath,
			ScenePkgPath: scenePkgPath,
			HasScenePkg:  hasScenePkg,
			Tags:         pj.Tags,
		})
	}
	return out, nil
}

// ScanLocalMedia discovers standalone local image/video files (or a single media file)
// under target within allowedRoots, without requiring Wallpaper Engine project.json files.
// When target is a directory that also contains Workshop project.json items, those items
// are skipped from the standalone scan so callers can combine both cleanly without duplicates.
func ScanLocalMedia(target string, allowedRoots []string) ([]WorkshopItem, error) {
	absTarget, err := ensureInsideAllowedRoots(target, allowedRoots)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return nil, err
	}
	makeItem := func(absFile, baseRoot string) (WorkshopItem, bool) {
		ext := strings.ToLower(filepath.Ext(absFile))
		kind := ""
		switch {
		case ext == ".gif":
			kind = "image"
		case allowedVideoExts[ext]:
			kind = "video"
		case allowedImageExts[ext]:
			kind = "image"
		default:
			return WorkshopItem{}, false
		}
		rel, rerr := filepath.Rel(baseRoot, absFile)
		if rerr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			rel = filepath.Base(absFile)
		}
		relSlash := filepath.ToSlash(rel)
		title := strings.TrimSuffix(filepath.Base(absFile), filepath.Ext(absFile))
		if strings.TrimSpace(title) == "" {
			title = filepath.Base(absFile)
		}
		preview := ""
		if kind == "image" {
			preview = absFile
		}
		return WorkshopItem{
			ID:          "local:" + relSlash,
			Title:       title,
			Type:        kind,
			Dir:         filepath.Dir(absFile),
			FilePath:    absFile,
			PreviewPath: preview,
		}, true
	}
	if !info.IsDir() {
		it, ok := makeItem(absTarget, filepath.Dir(absTarget))
		if !ok {
			return nil, fmt.Errorf("unsupported media file %q", filepath.Base(absTarget))
		}
		return []WorkshopItem{it}, nil
	}

	// Track directories that already contain project.json so we don't duplicate
	// Workshop preview/video files as standalone local media items.
	workshopDirs := map[string]bool{}
	for _, wd := range discoverWorkshopProjectDirs(absTarget) {
		workshopDirs[strings.ToLower(wd)] = true
	}

	type walkNode struct {
		dir   string
		depth int
	}
	queue := []walkNode{{dir: absTarget, depth: 0}}
	visited := 0
	var out []WorkshopItem
	for len(queue) > 0 && visited < maxManualScanDirs && len(out) < maxWorkshopEntries {
		cur := queue[0]
		queue = queue[1:]
		visited++
		if workshopDirs[strings.ToLower(cur.dir)] {
			continue
		}
		entries, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if len(out) >= maxWorkshopEntries {
				break
			}
			full := filepath.Join(cur.dir, e.Name())
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			if e.IsDir() {
				if cur.depth < 3 && !strings.HasPrefix(e.Name(), ".") {
					if absSub, err := cleanAbsPath(full); err == nil && isWithinRoot(absSub, absTarget) {
						queue = append(queue, walkNode{dir: absSub, depth: cur.depth + 1})
					}
				}
				continue
			}
			absFile, err := cleanAbsPath(full)
			if err != nil || !isWithinRoot(absFile, absTarget) {
				continue
			}
			if it, ok := makeItem(absFile, absTarget); ok {
				out = append(out, it)
			}
		}
	}
	return out, nil
}

func (r *Runtime) allowedMediaRoots() []string {
	var roots []string
	if dir := strings.TrimSpace(r.opts.Dir); dir != "" {
		roots = append(roots, dir)
	}
	if h := optionalHost(r.opts.Host); h.MediaFS != nil && h.MediaFS.AllowedRoots != nil {
		for _, root := range h.MediaFS.AllowedRoots(r.opts.Manifest.ID) {
			if s := strings.TrimSpace(root); s != "" && !slices.Contains(roots, s) {
				roots = append(roots, s)
			}
		}
	}
	return roots
}

func (r *Runtime) bindBackdropAndMediaFS(vm *goja.Runtime, cloudy, uiObj *goja.Object) {
	h := optionalHost(r.opts.Host)
	pluginID := r.opts.Manifest.ID

	bd := optionalHost(h.Backdrop)
	uiBd := r.hostBinder(vm, uiObj, PermUIBackdrop)
	uiBd("setBackdrop", bd.SetBackdrop != nil, func(c goja.FunctionCall) (any, error) {
		rawArg := c.Argument(0)
		spec := hostArg[HostBackdropSpec](vm, rawArg)
		if obj, ok := rawArg.(*goja.Object); ok {
			if v := obj.Get("opacity"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				spec.HasOpacity = true
			}
			if v := obj.Get("dim"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				spec.HasDim = true
			}
		}
		norm, err := ValidateBackdropSpec(spec, r.allowedMediaRoots())
		if err != nil {
			return nil, err
		}
		if err := bd.SetBackdrop(pluginID, norm); err != nil {
			return nil, err
		}
		bdID := norm.ID
		dispose := sync.OnceFunc(func() {
			if bd.ClearBackdrop != nil {
				bd.ClearBackdrop(pluginID, bdID)
			} else if bd.ClearPluginBackdrops != nil {
				bd.ClearPluginBackdrops(pluginID)
			}
		})
		r.bag.Add(DisposableFunc(func() {
			if bd.ClearPluginBackdrops != nil {
				bd.ClearPluginBackdrops(pluginID)
			} else {
				dispose()
			}
		}))
		obj := vm.NewObject()
		_ = obj.Set("dispose", dispose)
		return obj, nil
	})
	uiBd("clearBackdrop", bd.ClearBackdrop != nil || bd.ClearPluginBackdrops != nil, func(c goja.FunctionCall) (any, error) {
		id := ""
		if len(c.Arguments) > 0 && !goja.IsUndefined(c.Argument(0)) && !goja.IsNull(c.Argument(0)) {
			id = strings.TrimSpace(c.Argument(0).String())
		}
		if id == "" {
			if bd.ClearPluginBackdrops != nil {
				bd.ClearPluginBackdrops(pluginID)
			}
			return nil, nil
		}
		if bd.ClearBackdrop != nil {
			bd.ClearBackdrop(pluginID, id)
		}
		return nil, nil
	})

	fsObj := vm.NewObject()
	_ = cloudy.Set("fs", fsObj)
	mfs := optionalHost(h.MediaFS)
	fsBind := r.hostBinder(vm, fsObj, PermFSMediaRead)
	fsBind("scanWorkshop", mfs.AllowedRoots != nil, func(c goja.FunctionCall) (any, error) {
		rootDir := strings.TrimSpace(c.Argument(0).String())
		if rootDir == "" {
			return nil, errors.New("rootDir is required")
		}
		items, err := ScanWorkshopDir(rootDir, r.allowedMediaRoots())
		if err != nil {
			return nil, err
		}
		return hostList(items), nil
	})
	fsBind("scanLocalMedia", mfs.AllowedRoots != nil, func(c goja.FunctionCall) (any, error) {
		target := strings.TrimSpace(c.Argument(0).String())
		if target == "" {
			return nil, errors.New("path is required")
		}
		items, err := ScanLocalMedia(target, r.allowedMediaRoots())
		if err != nil {
			return nil, err
		}
		return hostList(items), nil
	})
}
