package qktest

import (
	"time"

	"github.com/OpenListTeam/OpenList/v4/internal/model"
	"github.com/OpenListTeam/OpenList/v4/pkg/utils"
)

type Resp struct {
	Status  int    `json:"status"`
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var _ model.Obj = (*File)(nil)

type File struct {
	Fid       string `json:"fid"`
	FileName  string `json:"file_name"`
	Size      int64  `json:"size"`
	File      bool   `json:"file"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (f *File) GetSize() int64          { return f.Size }
func (f *File) GetName() string         { return f.FileName }
func (f *File) ModTime() time.Time      { return time.UnixMilli(f.UpdatedAt) }
func (f *File) CreateTime() time.Time   { return time.UnixMilli(f.CreatedAt) }
func (f *File) IsDir() bool             { return !f.File }
func (f *File) GetHash() utils.HashInfo { return utils.HashInfo{} }
func (f *File) GetID() string           { return f.Fid }
func (f *File) GetPath() string         { return "" }

type SortResp struct {
	Resp
	Data struct {
		List []File `json:"list"`
	} `json:"data"`
	Metadata struct {
		Size  int    `json:"_size"`
		Page  int    `json:"_page"`
		Count int    `json:"_count"`
		Total int    `json:"_total"`
		Way   string `json:"way"`
	} `json:"metadata"`
}

type DownResp struct {
	Resp
	Data []struct {
		DownloadUrl string `json:"download_url"`
	} `json:"data"`
}

type CopyResp struct {
	Resp
	Data struct {
		TaskID string `json:"task_id"`
	} `json:"data"`
}

type TaskResp struct {
	Resp
	Data struct {
		Status int `json:"status"`
	} `json:"data"`
}
