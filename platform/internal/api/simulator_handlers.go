package api

import (
	"net/http"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/simulator"
	"github.com/gin-gonic/gin"
)

func (a *App) listSimulators(c *gin.Context) {
	OK(c, a.sim.List())
}

func (a *App) startSimulator(c *gin.Context) {
	var req simulator.StartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	st, err := a.sim.Start(req)
	if err != nil {
		Fail(c, http.StatusConflict, err.Error())
		return
	}
	OK(c, st)
}

func (a *App) stopSimulator(c *gin.Context) {
	var req struct {
		Phone string `json:"phone"`
		All   bool   `json:"all"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.All {
		a.sim.StopAll()
		OK(c, gin.H{"stopped_all": true})
		return
	}
	if req.Phone == "" {
		Fail(c, http.StatusBadRequest, "请指定 phone 或 all=true")
		return
	}
	stopped := a.sim.Stop(req.Phone)
	if !stopped {
		Fail(c, http.StatusNotFound, "模拟终端未运行")
		return
	}
	OK(c, gin.H{"stopped": true, "phone": req.Phone})
}
