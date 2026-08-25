package qktest

import (
	"github.com/OpenListTeam/OpenList/v4/internal/driver"
	"github.com/OpenListTeam/OpenList/v4/internal/op"
)

// Addition qktest（夸克 Cookie 版）配置。
type Addition struct {
	Cookie string `json:"cookie" required:"true" help:"夸克网页版完整 Cookie"`
	driver.RootID
}

type Conf struct {
	ua      string
	referer string
	api     string
	pr      string
}

func init() {
	op.RegisterDriver(func() driver.Driver {
		return &QkTest{
			config: driver.Config{
				Name:        "qktest",
				OnlyProxy:   true,
				DefaultRoot: "0",
			},
			conf: Conf{
				ua:      clientUA,
				referer: "https://pan.quark.cn",
				api:     "https://drive.quark.cn/1/clouddrive",
				pr:      "ucpro",
			},
		}
	})
}
