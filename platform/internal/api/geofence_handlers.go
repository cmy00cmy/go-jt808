package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/gin-gonic/gin"
)

type geofenceReq struct {
	OrgID     int64   `json:"org_id"`
	Name      string  `json:"name" binding:"required"`
	FenceType string  `json:"fence_type" binding:"required"` // polygon | circle
	RuleType  string  `json:"rule_type"`                     // enter | exit | both
	BindScope string  `json:"bind_scope"`                    // org | devices
	CenterLng float64 `json:"center_lng"`
	CenterLat float64 `json:"center_lat"`
	RadiusM   float64 `json:"radius_m"`
	GeoJSON   any     `json:"geojson"`
	Enabled   *bool   `json:"enabled"`
	Remark    string  `json:"remark"`
	DeviceIDs []int64 `json:"device_ids"`
}

func (a *App) listGeofences(c *gin.Context) {
	p := auth.Current(c)
	reqOrgID, _ := strconv.ParseInt(c.Query("org_id"), 10, 64)
	orgPath, ok := effectiveOrgFilter(p, reqOrgID, a.pool, c.Request.Context())
	if !ok {
		Fail(c, http.StatusForbidden, "无权访问该组织")
		return
	}

	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT g.id, g.org_id, o.name, g.name, g.fence_type, g.rule_type, g.bind_scope,
		       g.center_lng, g.center_lat, g.radius_m, g.geojson, g.enabled, g.remark, g.created_at, g.updated_at,
		       COALESCE(ARRAY_AGG(gb.device_id) FILTER (WHERE gb.device_id IS NOT NULL), ARRAY[]::BIGINT[]) AS device_ids
		FROM geofences g
		JOIN organizations o ON o.id = g.org_id
		LEFT JOIN geofence_bindings gb ON gb.geofence_id = g.id
		WHERE o.path LIKE $1 || '%'
		GROUP BY g.id, o.name
		ORDER BY g.id DESC
	`, orgPath)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	list := make([]gin.H, 0)
	for rows.Next() {
		var (
			id, orgID                       int64
			orgName, name, fType, rType     string
			bScope, remark                  string
			centerLng, centerLat, radiusM   *float64
			geojsonBytes                    []byte
			enabled                         bool
			createdAt, updatedAt            time.Time
			deviceIDs                       []int64
		)
		if err := rows.Scan(
			&id, &orgID, &orgName, &name, &fType, &rType, &bScope,
			&centerLng, &centerLat, &radiusM, &geojsonBytes, &enabled, &remark, &createdAt, &updatedAt, &deviceIDs,
		); err == nil {
			var geo any
			_ = json.Unmarshal(geojsonBytes, &geo)
			list = append(list, gin.H{
				"id": id, "org_id": orgID, "org_name": orgName, "name": name,
				"fence_type": fType, "rule_type": rType, "bind_scope": bScope,
				"center_lng": centerLng, "center_lat": centerLat, "radius_m": radiusM,
				"geojson": geo, "enabled": enabled, "remark": remark,
				"device_ids": deviceIDs, "created_at": createdAt, "updated_at": updatedAt,
			})
		}
	}
	OK(c, list)
}

func (a *App) createGeofence(c *gin.Context) {
	p := auth.Current(c)
	var req geofenceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "请填写完整的围栏参数: "+err.Error())
		return
	}
	orgID := p.OrgID
	if req.OrgID > 0 {
		orgID = req.OrgID
	}
	_, orgPath, err := lookupOrgPath(c.Request.Context(), a.pool, orgID)
	if err != nil || !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "目标组织无权操作")
		return
	}

	if req.RuleType == "" {
		req.RuleType = "both"
	}
	if req.BindScope == "" {
		req.BindScope = "org"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	geojsonStr, err := buildFenceGeoJSON(&req)
	if err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	var createdBy *int64
	if p.UserID > 0 {
		createdBy = &p.UserID
	}

	var id int64
	if req.FenceType == "circle" {
		err = tx.QueryRow(c.Request.Context(), `
			INSERT INTO geofences (org_id, name, fence_type, rule_type, bind_scope, center_lng, center_lat, radius_m, geojson, geom, enabled, remark, created_by)
			VALUES ($1, $2, 'circle', $3, $4, $5, $6, $7, $8::jsonb,
			        ST_Buffer(ST_SetSRID(ST_MakePoint($5, $6), 4326)::geography, $7)::geometry,
			        $9, $10, $11)
			RETURNING id
		`, orgID, strings.TrimSpace(req.Name), req.RuleType, req.BindScope, req.CenterLng, req.CenterLat, req.RadiusM, geojsonStr, enabled, req.Remark, createdBy).Scan(&id)
	} else {
		err = tx.QueryRow(c.Request.Context(), `
			INSERT INTO geofences (org_id, name, fence_type, rule_type, bind_scope, geojson, geom, enabled, remark, created_by)
			VALUES ($1, $2, 'polygon', $3, $4, $5::jsonb,
			        ST_SetSRID(ST_GeomFromGeoJSON($5), 4326),
			        $6, $7, $8)
			RETURNING id
		`, orgID, strings.TrimSpace(req.Name), req.RuleType, req.BindScope, geojsonStr, enabled, req.Remark, createdBy).Scan(&id)
	}
	if err != nil {
		Fail(c, http.StatusBadRequest, "保存 PostGIS 围栏失败: "+err.Error())
		return
	}

	if req.BindScope == "devices" && len(req.DeviceIDs) > 0 {
		if _, err := tx.Exec(c.Request.Context(), `
			INSERT INTO geofence_bindings (geofence_id, device_id)
			SELECT $1, id FROM devices WHERE id = ANY($2)
		`, id, req.DeviceIDs); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": id})
}

func (a *App) updateGeofence(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM geofences g JOIN organizations o ON o.id = g.org_id WHERE g.id = $1
	`, id).Scan(&orgPath); err != nil {
		Fail(c, http.StatusNotFound, "围栏不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权修改该围栏")
		return
	}

	var req geofenceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.RuleType == "" {
		req.RuleType = "both"
	}
	if req.BindScope == "" {
		req.BindScope = "org"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	geojsonStr, err := buildFenceGeoJSON(&req)
	if err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	if req.FenceType == "circle" {
		_, err = tx.Exec(c.Request.Context(), `
			UPDATE geofences
			SET name = $1, fence_type = 'circle', rule_type = $2, bind_scope = $3,
			    center_lng = $4, center_lat = $5, radius_m = $6, geojson = $7::jsonb,
			    geom = ST_Buffer(ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography, $6)::geometry,
			    enabled = $8, remark = $9, updated_at = NOW()
			WHERE id = $10
		`, strings.TrimSpace(req.Name), req.RuleType, req.BindScope, req.CenterLng, req.CenterLat, req.RadiusM, geojsonStr, enabled, req.Remark, id)
	} else {
		_, err = tx.Exec(c.Request.Context(), `
			UPDATE geofences
			SET name = $1, fence_type = 'polygon', rule_type = $2, bind_scope = $3,
			    center_lng = NULL, center_lat = NULL, radius_m = NULL, geojson = $4::jsonb,
			    geom = ST_SetSRID(ST_GeomFromGeoJSON($4), 4326),
			    enabled = $5, remark = $6, updated_at = NOW()
			WHERE id = $7
		`, strings.TrimSpace(req.Name), req.RuleType, req.BindScope, geojsonStr, enabled, req.Remark, id)
	}
	if err != nil {
		Fail(c, http.StatusBadRequest, "更新围栏失败: "+err.Error())
		return
	}

	if _, err := tx.Exec(c.Request.Context(), `DELETE FROM geofence_bindings WHERE geofence_id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if req.BindScope == "devices" && len(req.DeviceIDs) > 0 {
		if _, err := tx.Exec(c.Request.Context(), `
			INSERT INTO geofence_bindings (geofence_id, device_id)
			SELECT $1, id FROM devices WHERE id = ANY($2)
		`, id, req.DeviceIDs); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	a.geofenceEng.ResetFenceState(id)
	OK(c, gin.H{"id": id})
}

func (a *App) deleteGeofence(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM geofences g JOIN organizations o ON o.id = g.org_id WHERE g.id = $1
	`, id).Scan(&orgPath); err != nil {
		Fail(c, http.StatusNotFound, "围栏不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权删除该围栏")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM geofences WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	a.geofenceEng.ResetFenceState(id)
	OK(c, gin.H{"deleted": true})
}

func buildFenceGeoJSON(req *geofenceReq) (string, error) {
	if req.FenceType == "circle" {
		if req.RadiusM <= 0 {
			return "", fmt.Errorf("圆形围栏半径必须大于 0")
		}
		if req.GeoJSON != nil {
			b, err := json.Marshal(req.GeoJSON)
			if err == nil {
				return string(b), nil
			}
		}
		b, _ := json.Marshal(map[string]any{
			"type":        "Point",
			"coordinates": []float64{req.CenterLng, req.CenterLat},
		})
		return string(b), nil
	}
	if req.FenceType != "polygon" {
		return "", fmt.Errorf("不支持的围栏类型: %s", req.FenceType)
	}
	if req.GeoJSON == nil {
		return "", fmt.Errorf("多边形围栏必须提供 geojson")
	}
	// Accept either a GeoJSON Feature{geometry: ...} or a bare Geometry{type: "Polygon", coordinates: ...}
	b, err := json.Marshal(req.GeoJSON)
	if err != nil {
		return "", err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err == nil {
		if typ, _ := m["type"].(string); typ == "Feature" {
			if geom, ok := m["geometry"]; ok {
				gb, _ := json.Marshal(geom)
				return string(gb), nil
			}
		}
	}
	return string(b), nil
}

func (a *App) spatialNearby(c *gin.Context) {
	p := auth.Current(c)
	lng, err1 := strconv.ParseFloat(c.Query("lng"), 64)
	lat, err2 := strconv.ParseFloat(c.Query("lat"), 64)
	radiusM, err3 := strconv.ParseFloat(c.DefaultQuery("radius_m", "5000"), 64)
	if err1 != nil || err2 != nil || err3 != nil || radiusM <= 0 {
		Fail(c, http.StatusBadRequest, "请提供有效的 lng、lat 和 radius_m")
		return
	}
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}

	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT d.id, d.org_id, o.name, d.phone, d.plate_no, d.alias, d.online,
		       d.last_lng, d.last_lat, d.last_speed, d.last_direction, d.last_gps_time,
		       ST_Distance(d.last_geom::geography, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography) AS distance_m
		FROM devices d
		JOIN organizations o ON o.id = d.org_id
		WHERE o.path LIKE $3 || '%'
		  AND d.last_geom IS NOT NULL
		  AND ST_DWithin(d.last_geom::geography, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, $4)
		ORDER BY distance_m ASC
		LIMIT 200
	`, lng, lat, prefix, radiusM)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	items := make([]gin.H, 0)
	for rows.Next() {
		var (
			id, orgID              int64
			orgName, phone, plate  string
			alias                  string
			online                 bool
			dlng, dlat, speed, dst float64
			dir                    int
			gpsTime                *time.Time
		)
		if err := rows.Scan(&id, &orgID, &orgName, &phone, &plate, &alias, &online, &dlng, &dlat, &speed, &dir, &gpsTime, &dst); err == nil {
			items = append(items, gin.H{
				"id": id, "org_id": orgID, "org_name": orgName,
				"phone": phone, "plate_no": plate, "alias": alias, "online": online,
				"last_lng": dlng, "last_lat": dlat, "last_speed": speed,
				"last_direction": dir, "last_gps_time": gpsTime,
				"distance_m": dst,
			})
		}
	}
	OK(c, gin.H{"count": len(items), "items": items})
}

func (a *App) spatialBBox(c *gin.Context) {
	p := auth.Current(c)
	var req struct {
		MinLng float64 `json:"min_lng"`
		MinLat float64 `json:"min_lat"`
		MaxLng float64 `json:"max_lng"`
		MaxLat float64 `json:"max_lat"`
		GeoJSON any    `json:"geojson"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "无效的空间范围参数")
		return
	}
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}

	var (
		rowsErr error
		items   = make([]gin.H, 0)
	)
	if req.GeoJSON != nil {
		gb, _ := json.Marshal(req.GeoJSON)
		rows, err := a.pool.Query(c.Request.Context(), `
			SELECT d.id, d.org_id, o.name, d.phone, d.plate_no, d.alias, d.online,
			       d.last_lng, d.last_lat, d.last_speed, d.last_direction, d.last_gps_time
			FROM devices d
			JOIN organizations o ON o.id = d.org_id
			WHERE o.path LIKE $1 || '%'
			  AND d.last_geom IS NOT NULL
			  AND ST_Within(d.last_geom, ST_SetSRID(ST_GeomFromGeoJSON($2), 4326))
			LIMIT 500
		`, prefix, string(gb))
		rowsErr = err
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, orgID int64
				var orgName, phone, plate, alias string
				var online bool
				var dlng, dlat, speed float64
				var dir int
				var gpsTime *time.Time
				if err := rows.Scan(&id, &orgID, &orgName, &phone, &plate, &alias, &online, &dlng, &dlat, &speed, &dir, &gpsTime); err == nil {
					items = append(items, gin.H{
						"id": id, "org_id": orgID, "org_name": orgName,
						"phone": phone, "plate_no": plate, "alias": alias, "online": online,
						"last_lng": dlng, "last_lat": dlat, "last_speed": speed,
						"last_direction": dir, "last_gps_time": gpsTime,
					})
				}
			}
		}
	} else {
		rows, err := a.pool.Query(c.Request.Context(), `
			SELECT d.id, d.org_id, o.name, d.phone, d.plate_no, d.alias, d.online,
			       d.last_lng, d.last_lat, d.last_speed, d.last_direction, d.last_gps_time
			FROM devices d
			JOIN organizations o ON o.id = d.org_id
			WHERE o.path LIKE $1 || '%'
			  AND d.last_geom IS NOT NULL
			  AND ST_Within(d.last_geom, ST_MakeEnvelope($2, $3, $4, $5, 4326))
			LIMIT 500
		`, prefix, req.MinLng, req.MinLat, req.MaxLng, req.MaxLat)
		rowsErr = err
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, orgID int64
				var orgName, phone, plate, alias string
				var online bool
				var dlng, dlat, speed float64
				var dir int
				var gpsTime *time.Time
				if err := rows.Scan(&id, &orgID, &orgName, &phone, &plate, &alias, &online, &dlng, &dlat, &speed, &dir, &gpsTime); err == nil {
					items = append(items, gin.H{
						"id": id, "org_id": orgID, "org_name": orgName,
						"phone": phone, "plate_no": plate, "alias": alias, "online": online,
						"last_lng": dlng, "last_lat": dlat, "last_speed": speed,
						"last_direction": dir, "last_gps_time": gpsTime,
					})
				}
			}
		}
	}
	if rowsErr != nil {
		Fail(c, http.StatusBadRequest, "空间检索失败: "+rowsErr.Error())
		return
	}
	OK(c, gin.H{"count": len(items), "items": items})
}
