package sandboxes

import (
	"io"
	"net/http"
	"os"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
	"app/support/api"
	sandboxfs "app/support/sandbox"
)

func Archive(r *web.Request) *web.Response {
	sessionID := r.PathValue("sandbox")
	if _, err := uuid.Parse(sessionID); err != nil {
		return api.Error(http.StatusNotFound, "沙箱不存在。")
	}
	session, err := model.Find[models.SandboxSession](r, sessionID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.Error(http.StatusNotFound, "沙箱不存在。")
		}
		return web.Fail(err)
	}
	if _, err := actions.AuthorizeWorkspace(r, session.WorkspaceID); err != nil {
		return web.Fail(err)
	}

	dir := sandboxfs.Directory(services.From(r).SandboxRoot, session.WorkspaceID, sessionID)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return api.Error(http.StatusNotFound, "沙箱中还没有可下载的文件。")
	}
	summary, err := sandboxfs.InspectArchive(dir)
	if err != nil {
		return api.Error(http.StatusRequestEntityTooLarge, err.Error())
	}
	if summary.Files == 0 {
		return api.Error(http.StatusNotFound, "沙箱中还没有可下载的文件。")
	}

	return web.StreamDownload("dotty-sandbox-"+sessionID[:8]+".zip", func(w io.Writer) error {
		return sandboxfs.WriteArchive(w, dir)
	})
}
