package qktest

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/OpenListTeam/OpenList/v4/drivers/base"
	"github.com/OpenListTeam/OpenList/v4/internal/driver"
	"github.com/OpenListTeam/OpenList/v4/internal/model"
	"github.com/OpenListTeam/OpenList/v4/pkg/utils"
	"github.com/go-resty/resty/v2"
)

const (
	listPageSize        = 200
	downloadURLTTL      = 5 * time.Minute
	downloadConcurrency = 3
	downloadPartSize    = 10 * utils.MB
)

// QkTest 夸克网盘（Cookie 版）驱动，行为对齐 LitePan 的 Quark 实现：
// 直链不支持 302，必须本机代理并携带 Cookie/UA/Referer 请求头。
type QkTest struct {
	model.Storage
	Addition
	config driver.Config
	conf   Conf

	mu                sync.Mutex
	cookie            string // 运行期 Cookie（含吸收的 __puus/__pus 增量）
	lastCookieChanged bool
}

func (d *QkTest) Config() driver.Config {
	return d.config
}

func (d *QkTest) GetAddition() driver.Additional {
	return &d.Addition
}

func (d *QkTest) Init(ctx context.Context) error {
	d.mu.Lock()
	// UpdateStorage 会复用驱动实例。每次初始化都要使用本次保存的 Cookie。
	d.cookie = strings.TrimSpace(d.Addition.Cookie)
	d.lastCookieChanged = false
	empty := d.cookie == ""
	d.mu.Unlock()
	if empty {
		return errors.New("cookie 不能为空")
	}

	// 对齐 LitePan 的 ForceProxy：夸克直链必须经本机代理。
	// 每次启动无条件强制，避免存储设置被改成 302 重定向后播放必失败。
	// initStorage 在 Init 返回后会自动持久化存储设置。
	d.WebProxy = true
	d.WebdavPolicy = "native_proxy"

	_, err := d.request(http.MethodGet, "/config", nil, nil)
	return err
}

func (d *QkTest) Drop(ctx context.Context) error {
	return nil
}

func (d *QkTest) List(ctx context.Context, dir model.Obj, args model.ListArgs) ([]model.Obj, error) {
	return d.getFiles(dir.GetID())
}

func (d *QkTest) Link(ctx context.Context, file model.Obj, args model.LinkArgs) (*model.Link, error) {
	link, err := d.getDownloadLink(file.GetID(), args)
	if err != nil && d.consumeCookieChanged() {
		// Cookie 刚被上游刷新过，用新 Cookie 立即重试一次。
		link, err = d.getDownloadLink(file.GetID(), args)
	}
	if err != nil {
		return nil, err
	}
	return link, nil
}

func (d *QkTest) MakeDir(ctx context.Context, parentDir model.Obj, dirName string) error {
	data := base.Json{
		"pdir_fid":      d.normalizeParent(parentDir.GetID()),
		"file_name":     dirName,
		"dir_init_lock": false,
		"dir_path":      "",
	}
	_, err := d.request(http.MethodPost, "/file", func(req *resty.Request) {
		req.SetBody(data)
	}, nil)
	d.converge(ctx)
	return err
}

func (d *QkTest) Move(ctx context.Context, srcObj, dstDir model.Obj) error {
	data := base.Json{
		"action_type":  1,
		"exclude_fids": []string{},
		"filelist":     []string{srcObj.GetID()},
		"to_pdir_fid":  d.normalizeParent(dstDir.GetID()),
	}
	_, err := d.request(http.MethodPost, "/file/move", func(req *resty.Request) {
		req.SetBody(data)
	}, nil)
	d.converge(ctx)
	return err
}

func (d *QkTest) Rename(ctx context.Context, srcObj model.Obj, newName string) error {
	data := base.Json{
		"fid":       srcObj.GetID(),
		"file_name": newName,
	}
	_, err := d.request(http.MethodPost, "/file/rename", func(req *resty.Request) {
		req.SetQueryParam("uc_param_str", "")
		req.SetBody(data)
	}, nil)
	d.converge(ctx)
	return err
}

func (d *QkTest) Copy(ctx context.Context, srcObj, dstDir model.Obj) error {
	data := base.Json{
		"filelist":    []string{srcObj.GetID()},
		"to_pdir_fid": d.normalizeParent(dstDir.GetID()),
	}
	var resp CopyResp
	if _, err := d.request(http.MethodPost, "/file/copy", func(req *resty.Request) {
		req.SetBody(data)
	}, &resp); err != nil {
		return err
	}
	taskID := strings.TrimSpace(resp.Data.TaskID)
	if taskID == "" {
		return errors.New("qktest: copy task missing task_id")
	}
	d.converge(ctx)
	return d.waitTask(ctx, taskID)
}

func (d *QkTest) Remove(ctx context.Context, obj model.Obj) error {
	data := base.Json{
		"action_type":  1,
		"exclude_fids": []string{},
		"filelist":     []string{obj.GetID()},
	}
	_, err := d.request(http.MethodPost, "/file/delete", func(req *resty.Request) {
		req.SetBody(data)
	}, nil)
	d.converge(ctx)
	return err
}

// waitTask 轮询夸克异步任务直至完成（status==2）。
func (d *QkTest) waitTask(ctx context.Context, taskID string) error {
	for i := 0; i < 30; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		var resp TaskResp
		if _, err := d.request(http.MethodGet, "/task", func(req *resty.Request) {
			req.SetQueryParams(map[string]string{
				"task_id":     taskID,
				"retry_index": "0",
			})
		}, &resp); err != nil {
			return err
		}
		if resp.Data.Status == 2 {
			return nil
		}
	}
	return errors.New("qktest: copy task timeout, refresh later to check result")
}

var (
	_ driver.Driver = (*QkTest)(nil)
	_ driver.Mkdir  = (*QkTest)(nil)
	_ driver.Move   = (*QkTest)(nil)
	_ driver.Rename = (*QkTest)(nil)
	_ driver.Copy   = (*QkTest)(nil)
	_ driver.Remove = (*QkTest)(nil)
)
