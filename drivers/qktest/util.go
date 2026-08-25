package qktest

import (
	"context"
	"errors"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/OpenListTeam/OpenList/v4/drivers/base"
	"github.com/OpenListTeam/OpenList/v4/internal/model"
	"github.com/OpenListTeam/OpenList/v4/internal/op"
	"github.com/go-resty/resty/v2"
)

// clientUA 与 LitePan 一致：夸克桌面客户端（Electron）UA，API 请求与下载直链均使用。
const clientUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) quark-cloud-drive/2.5.20 Chrome/100.0.4896.160 Electron/18.3.5.4-b478491100 Safari/537.36 Channel/pckk_other_ch"

// request 统一 API 封装：固定 UA/Referer/pr/fr 参数，携带运行期 Cookie，
// 并在每次响应后吸收 __puus/__pus 增量 Cookie。
func (d *QkTest) request(method, pathname string, callback base.ReqCallback, out any) ([]byte, error) {
	u := d.conf.api + pathname
	req := base.RestyClient.R()
	req.SetHeaders(map[string]string{
		"Cookie":  d.currentCookie(),
		"Accept":  "application/json, text/plain, */*",
		"Referer": d.conf.referer,
		// 关键：API 请求必须带夸克客户端 UA。夸克对 /file/download 按 UA 区分策略，
		// 浏览器/未知 UA 会触发非会员单文件大小限制（code 23018 download file size limit），
		// 客户端 UA 则正常下发直链。须与直链拉流时的 UA 保持一致。
		"User-Agent": d.conf.ua,
	})
	req.SetQueryParam("pr", d.conf.pr)
	req.SetQueryParam("fr", "pc")
	if callback != nil {
		callback(req)
	}
	if out != nil {
		req.SetResult(out)
	}
	var e Resp
	req.SetError(&e)
	res, err := req.Execute(method, u)
	if err != nil {
		return nil, err
	}
	d.absorbSetCookie(res.Cookies())

	if e.Status >= 400 || e.Code != 0 {
		msg := strings.TrimSpace(e.Message)
		if msg == "" {
			msg = "unknown error"
		}
		return nil, errors.New(msg)
	}
	return res.Body(), nil
}

func (d *QkTest) rootID() string {
	if id := strings.TrimSpace(d.RootFolderID); id != "" {
		return id
	}
	return "0"
}

func (d *QkTest) normalizeParent(id string) string {
	switch strings.TrimSpace(id) {
	case "", "/", "root", "0":
		return d.rootID()
	default:
		return id
	}
}

// getFiles 分页列出目录内容（与 LitePan 一致：空页或不足一页即停止）。
func (d *QkTest) getFiles(parent string) ([]model.Obj, error) {
	files := make([]model.Obj, 0)
	parent = d.normalizeParent(parent)
	for page := 1; ; page++ {
		var resp SortResp
		_, err := d.request(http.MethodGet, "/file/sort", func(req *resty.Request) {
			req.SetQueryParams(map[string]string{
				"pdir_fid":             parent,
				"_page":                strconv.Itoa(page),
				"_size":                strconv.Itoa(listPageSize),
				"_fetch_total":         "1",
				"fetch_all_file":       "1",
				"fetch_risk_file_name": "1",
			})
		}, &resp)
		if err != nil {
			return nil, err
		}
		for i := range resp.Data.List {
			f := resp.Data.List[i]
			f.FileName = html.UnescapeString(f.FileName)
			files = append(files, &f)
		}
		if len(resp.Data.List) < listPageSize {
			break
		}
	}
	return files, nil
}

// getDownloadLink 获取下载直链。返回的 Link 携带 Cookie/Referer/UA 头，
// 并设置 Concurrency/PartSize 与 5 分钟过期时间（对齐 LitePan downloadURLTTLSeconds）。
// 由于 OnlyProxy 强制本机代理，OpenList 会带着这些头代理拉流，绝不 302 给客户端。
func (d *QkTest) getDownloadLink(fid string, args model.LinkArgs) (*model.Link, error) {
	data := base.Json{
		"fids": []string{fid},
	}
	var resp DownResp
	_, err := d.request(http.MethodPost, "/file/download", func(req *resty.Request) {
		req.SetBody(data)
	}, &resp)
	if err != nil {
		return nil, err
	}
	if len(resp.Data) == 0 || strings.TrimSpace(resp.Data[0].DownloadUrl) == "" {
		return nil, errors.New("qktest: no download url returned")
	}

	header := http.Header{}
	header.Set("Cookie", d.currentCookie())
	// 对齐 LitePan：下载直链的 Referer 带尾部斜杠
	header.Set("Referer", d.conf.referer+"/")
	header.Set("User-Agent", resolveDownloadUA(args))

	expiration := downloadURLTTL
	return &model.Link{
		URL:         resp.Data[0].DownloadUrl,
		Header:      header,
		Concurrency: downloadConcurrency,
		PartSize:    downloadPartSize,
		Expiration:  &expiration,
	}, nil
}

// resolveDownloadUA 对齐 LitePan：客户端 UA 已是夸克/UC 客户端则透传，否则强制内置 UA，
// 保证直链请求 UA 与获取直链时的 UA 一致，避免上游校验失败。
func resolveDownloadUA(args model.LinkArgs) string {
	ua := ""
	if args.Header != nil {
		ua = args.Header.Get("User-Agent")
	}
	lower := strings.ToLower(ua)
	if strings.Contains(lower, "quark-cloud-drive") || strings.Contains(lower, "uc-cloud-drive") {
		return ua
	}
	return clientUA
}

// converge 写操作后的短暂等待，规避夸克写后最终一致（对齐 LitePan convergeDelayMS）。
func (d *QkTest) converge(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(500 * time.Millisecond):
	}
}

func (d *QkTest) currentCookie() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cookie
}

// consumeCookieChanged 读取并清空「上次响应是否吸收了新 Cookie」标记。
func (d *QkTest) consumeCookieChanged() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	changed := d.lastCookieChanged
	d.lastCookieChanged = false
	return changed
}

// absorbSetCookie 吸收夸克下发的 __puus/__pus 增量 Cookie，合并后回写持久化。
func (d *QkTest) absorbSetCookie(cookies []*http.Cookie) {
	if len(cookies) == 0 {
		return
	}
	incoming := make(map[string]string)
	for _, c := range cookies {
		if c == nil || c.Value == "" {
			continue
		}
		if c.Name == "__puus" || c.Name == "__pus" {
			incoming[c.Name] = c.Value
		}
	}
	if len(incoming) == 0 {
		return
	}

	d.mu.Lock()
	keys, vals := parseCookie(d.cookie)
	changed := false
	for name, val := range incoming {
		if vals[name] != val {
			if _, ok := vals[name]; !ok {
				keys = append(keys, name)
			}
			vals[name] = val
			changed = true
		}
	}
	if !changed {
		d.mu.Unlock()
		return
	}
	newCookie := buildCookie(keys, vals)
	d.cookie = newCookie
	d.lastCookieChanged = true
	d.mu.Unlock()

	d.Addition.Cookie = newCookie
	op.MustSaveDriverStorage(d)
}

func parseCookie(s string) ([]string, map[string]string) {
	keys := make([]string, 0)
	vals := make(map[string]string)
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.Index(part, "=")
		if i < 0 {
			continue
		}
		k := strings.TrimSpace(part[:i])
		if k == "" {
			continue
		}
		if _, ok := vals[k]; !ok {
			keys = append(keys, k)
		}
		vals[k] = strings.TrimSpace(part[i+1:])
	}
	return keys, vals
}

func buildCookie(keys []string, vals map[string]string) string {
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+vals[k])
	}
	return strings.Join(parts, "; ")
}
