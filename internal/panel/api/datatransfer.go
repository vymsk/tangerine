package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"mikan/internal/panel/store"
	"mikan/internal/panel/store/db"
)

// Data export and import (datatransfer): readable JSON snapshots of users, tariffs, nodes,
// inbounds, and panel settings for painless migration to another server or a clean install.
// Everything here is session-only because exports carry subscription tokens and node configs.

const dataExportVersion = 1

// blockedExportSettings are server-bound secrets or runtime state that should not be
// exported or overwritten by a JSON data transfer.
var blockedExportSettings = map[string]bool{
	"tg_backup_password": true,
	"tg_backup_state":    true,
	"acme_eab_hmac":      true,
}

type ExportTariff struct {
	Name          string `json:"name"`
	TrafficLimit  *int64 `json:"traffic_limit,omitempty"`
	DurationDays  int64  `json:"duration_days"`
	DeviceLimit   *int64 `json:"device_limit,omitempty"`
	ResetStrategy string `json:"reset_strategy"`
	PriceLabel    string `json:"price_label,omitempty"`
	Sort          int64  `json:"sort"`
	BillingDay    *int64 `json:"billing_day,omitempty"`
	PriceStars    *int64 `json:"price_stars,omitempty"`
	PriceRub      *int64 `json:"price_rub,omitempty"`
	OnSale        bool   `json:"on_sale"`
	SpeedLimit    *int64 `json:"speed_limit,omitempty"`
	Description   string `json:"description,omitempty"`
}

type ExportNode struct {
	Name       string `json:"name"`
	IsLocal    bool   `json:"is_local,omitempty"`
	Address    string `json:"address"`
	PublicHost string `json:"public_host,omitempty"`
	Domain     string `json:"domain,omitempty"`
	CertSha256 string `json:"cert_sha256,omitempty"`
	Enabled    bool   `json:"enabled"`
	PublicName string `json:"public_name,omitempty"`
	Sort       int64  `json:"sort"`
	Country    string `json:"country,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Tags       string `json:"tags,omitempty"`
}

type ExportInbound struct {
	NodeName    string `json:"node_name"`
	NodeIsLocal bool   `json:"node_is_local,omitempty"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Preset      string `json:"preset"`
	Port        string `json:"port"`
	Enabled     bool   `json:"enabled"`
	Config      string `json:"config,omitempty"`
	Listen      string `json:"listen,omitempty"`
	Tags        string `json:"tags,omitempty"`
}

type ExportUser struct {
	Name          string `json:"name"`
	Contact       string `json:"contact,omitempty"`
	Note          string `json:"note,omitempty"`
	Tags          string `json:"tags,omitempty"`
	Status        string `json:"status,omitempty"`
	TariffName    string `json:"tariff_name,omitempty"`
	TrafficLimit  *int64 `json:"traffic_limit,omitempty"`
	DeviceLimit   *int64 `json:"device_limit,omitempty"`
	ResetStrategy string `json:"reset_strategy"`
	PeriodDays    int64  `json:"period_days"`
	PeriodStart   int64  `json:"period_start"`
	ExpiresAt     *int64 `json:"expires_at,omitempty"`
	SubToken      string `json:"sub_token,omitempty"`
	BillingDay    *int64 `json:"billing_day,omitempty"`
	Source        string `json:"source,omitempty"`
	SpeedLimit    *int64 `json:"speed_limit,omitempty"`
}

type ExportBundle struct {
	Version      int               `json:"version"`
	ExportedAt   time.Time         `json:"exported_at"`
	PanelVersion string            `json:"panel_version,omitempty"`
	Tariffs      []ExportTariff    `json:"tariffs,omitempty"`
	Nodes        []ExportNode      `json:"nodes,omitempty"`
	Inbounds     []ExportInbound   `json:"inbounds,omitempty"`
	Users        []ExportUser      `json:"users,omitempty"`
	Settings     map[string]string `json:"settings,omitempty"`
}

type exportDataInput struct {
	Body struct {
		Tariffs  *bool `json:"tariffs,omitempty" doc:"Включить тарифы (по умолчанию true)"`
		Nodes    *bool `json:"nodes,omitempty" doc:"Включить ноды (по умолчанию true)"`
		Inbounds *bool `json:"inbounds,omitempty" doc:"Включить инбаунды (по умолчанию true)"`
		Users    *bool `json:"users,omitempty" doc:"Включить пользователей (по умолчанию true)"`
		Settings *bool `json:"settings,omitempty" doc:"Включить настройки панели (по умолчанию true)"`
	}
}

type exportDataOutput struct{ Body ExportBundle }

type ImportSectionStats struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

type ImportDataResult struct {
	DryRun   bool               `json:"dry_run"`
	Tariffs  ImportSectionStats `json:"tariffs"`
	Nodes    ImportSectionStats `json:"nodes"`
	Inbounds ImportSectionStats `json:"inbounds"`
	Users    ImportSectionStats `json:"users"`
	Settings ImportSectionStats `json:"settings"`
	Warnings []string           `json:"warnings"`
}

type importDataInput struct {
	Body struct {
		Bundle   ExportBundle `json:"bundle"`
		DryRun   bool         `json:"dry_run,omitempty" doc:"Только проверить файл и посчитать изменения без записи в БД"`
		Conflict string       `json:"conflict,omitempty" enum:"skip,overwrite," doc:"Как поступать с дубликатами: skip (по умолчанию) или overwrite (для настроек)"`
		Tariffs  *bool        `json:"tariffs,omitempty"`
		Nodes    *bool        `json:"nodes,omitempty"`
		Inbounds *bool        `json:"inbounds,omitempty"`
		Users    *bool        `json:"users,omitempty"`
		Settings *bool        `json:"settings,omitempty"`
	}
}

type importDataOutput struct{ Body ImportDataResult }

func (h *handlers) registerDataTransfer() {
	tags := []string{"settings"}
	huma.Register(h.api, huma.Operation{
		OperationID: "export-data",
		Metadata:    sessionOnly,
		Extensions:  sessionOnlyExt,
		Method:      http.MethodPost,
		Path:        "/api/v1/data/export",
		Summary:     "Экспорт данных панели в JSON",
		Description: "Выгружает выбранные разделы (пользователи, тарифы, ноды, инбаунды, настройки) в читаемый JSON для переноса на другой сервер.",
		Tags:        tags,
	}, h.exportData)
	huma.Register(h.api, huma.Operation{
		OperationID: "import-data",
		Metadata:    sessionOnly,
		Extensions:  sessionOnlyExt,
		Method:      http.MethodPost,
		Path:        "/api/v1/data/import",
		Summary:     "Импорт данных панели из JSON",
		Description: "Валидирует и загружает JSON-файл экспорта с защитой от дубликатов. Поддерживает режим проверки (dry_run).",
		Tags:        tags,
	}, h.importData)
}

func boolOrDefault(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func ptrToNullInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

func (h *handlers) exportData(ctx context.Context, in *exportDataInput) (*exportDataOutput, error) {
	wantTariffs := boolOrDefault(in.Body.Tariffs, true)
	wantNodes := boolOrDefault(in.Body.Nodes, true)
	wantInbounds := boolOrDefault(in.Body.Inbounds, true)
	wantUsers := boolOrDefault(in.Body.Users, true)
	wantSettings := boolOrDefault(in.Body.Settings, true)

	if !wantTariffs && !wantNodes && !wantInbounds && !wantUsers && !wantSettings {
		return nil, huma.Error400BadRequest("nothing_selected")
	}

	now := time.Now().UTC()
	if h.d.Now != nil {
		now = h.d.Now().UTC()
	}

	bundle := ExportBundle{
		Version:      dataExportVersion,
		ExportedAt:   now,
		PanelVersion: h.d.Version,
	}

	tariffNames := map[int64]string{}
	if wantTariffs || wantUsers {
		tariffs, err := h.d.Store.Q.ListTariffs(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range tariffs {
			tariffNames[t.ID] = t.Name
		}
		if wantTariffs {
			bundle.Tariffs = make([]ExportTariff, 0, len(tariffs))
			for _, t := range tariffs {
				bundle.Tariffs = append(bundle.Tariffs, ExportTariff{
					Name:          t.Name,
					TrafficLimit:  nullInt64Ptr(t.TrafficLimit),
					DurationDays:  t.DurationDays,
					DeviceLimit:   nullInt64Ptr(t.DeviceLimit),
					ResetStrategy: t.ResetStrategy,
					PriceLabel:    t.PriceLabel,
					Sort:          t.Sort,
					BillingDay:    nullInt64Ptr(t.BillingDay),
					PriceStars:    nullInt64Ptr(t.PriceStars),
					PriceRub:      nullInt64Ptr(t.PriceRub),
					OnSale:        t.OnSale != 0,
					SpeedLimit:    nullInt64Ptr(t.SpeedLimit),
					Description:   t.Description,
				})
			}
		}
	}

	nodeNames := map[int64]string{}
	if wantNodes || wantInbounds {
		nodes, err := h.d.Store.Q.ListNodes(ctx)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			nodeNames[n.ID] = n.Name
		}
		if wantNodes {
			bundle.Nodes = make([]ExportNode, 0, len(nodes))
			for _, n := range nodes {
				bundle.Nodes = append(bundle.Nodes, ExportNode{
					Name:       n.Name,
					IsLocal:    n.ID == store.LocalNode,
					Address:    n.Address,
					PublicHost: n.PublicHost,
					Domain:     n.Domain,
					CertSha256: n.CertSha256,
					Enabled:    n.Enabled != 0,
					PublicName: n.PublicName,
					Sort:       n.Sort,
					Country:    n.Country,
					Mode:       n.Mode,
					Tags:       n.Tags,
				})
			}
		}
	}

	if wantInbounds {
		inbounds, err := h.d.Store.Q.ListInbounds(ctx)
		if err != nil {
			return nil, err
		}
		bundle.Inbounds = make([]ExportInbound, 0, len(inbounds))
		for _, ib := range inbounds {
			bundle.Inbounds = append(bundle.Inbounds, ExportInbound{
				NodeName:    nodeNames[ib.NodeID],
				NodeIsLocal: ib.NodeID == store.LocalNode,
				Name:        ib.Name,
				DisplayName: ib.DisplayName,
				Preset:      ib.Preset,
				Port:        ib.Port,
				Enabled:     ib.Enabled != 0,
				Config:      ib.Config,
				Listen:      ib.Listen,
				Tags:        ib.Tags,
			})
		}
	}

	if wantUsers {
		users, err := h.d.Store.Q.ListUsers(ctx)
		if err != nil {
			return nil, err
		}
		bundle.Users = make([]ExportUser, 0, len(users))
		for _, u := range users {
			var tName string
			if u.TariffID.Valid {
				tName = tariffNames[u.TariffID.Int64]
			}
			bundle.Users = append(bundle.Users, ExportUser{
				Name:          u.Name,
				Contact:       u.Contact,
				Note:          u.Note,
				Tags:          u.Tags,
				Status:        u.Status,
				TariffName:    tName,
				TrafficLimit:  nullInt64Ptr(u.TrafficLimit),
				DeviceLimit:   nullInt64Ptr(u.DeviceLimit),
				ResetStrategy: u.ResetStrategy,
				PeriodDays:    u.PeriodDays,
				PeriodStart:   u.PeriodStart,
				ExpiresAt:     nullInt64Ptr(u.ExpiresAt),
				SubToken:      u.SubToken,
				BillingDay:    nullInt64Ptr(u.BillingDay),
				Source:        u.Source,
				SpeedLimit:    nullInt64Ptr(u.SpeedLimit),
			})
		}
	}

	if wantSettings {
		rows, err := h.d.Store.DB.QueryContext(ctx, `SELECT key, value FROM settings ORDER BY key`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		settingsMap := map[string]string{}
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return nil, err
			}
			if blockedExportSettings[k] {
				continue
			}
			settingsMap[k] = v
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		bundle.Settings = settingsMap
	}

	h.audit(ctx, sessionOf(ctx).AdminID, "data.export", "settings", "", map[string]any{
		"tariffs":  len(bundle.Tariffs),
		"nodes":    len(bundle.Nodes),
		"inbounds": len(bundle.Inbounds),
		"users":    len(bundle.Users),
		"settings": len(bundle.Settings),
	})

	return &exportDataOutput{Body: bundle}, nil
}

func generateSubToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (h *handlers) importData(ctx context.Context, in *importDataInput) (*importDataOutput, error) {
	b := in.Body.Bundle
	if b.Version != dataExportVersion {
		return nil, fieldErr("body.bundle.version", "invalid_export_version")
	}

	wantTariffs := boolOrDefault(in.Body.Tariffs, true) && len(b.Tariffs) > 0
	wantNodes := boolOrDefault(in.Body.Nodes, true) && len(b.Nodes) > 0
	wantInbounds := boolOrDefault(in.Body.Inbounds, true) && len(b.Inbounds) > 0
	wantUsers := boolOrDefault(in.Body.Users, true) && len(b.Users) > 0
	wantSettings := boolOrDefault(in.Body.Settings, true) && len(b.Settings) > 0

	if !wantTariffs && !wantNodes && !wantInbounds && !wantUsers && !wantSettings {
		return nil, huma.Error400BadRequest("nothing_selected")
	}

	overwrite := in.Body.Conflict == "overwrite"
	dryRun := in.Body.DryRun

	now := time.Now().UTC().Unix()
	if h.d.Now != nil {
		now = h.d.Now().UTC().Unix()
	}

	res := ImportDataResult{
		DryRun:   dryRun,
		Warnings: []string{},
	}

	apply := func(q *db.Queries) error {
		// 1. Tariffs
		existingTariffs, err := q.ListTariffs(ctx)
		if err != nil {
			return err
		}
		tariffByName := make(map[string]int64, len(existingTariffs))
		for _, t := range existingTariffs {
			tariffByName[strings.ToLower(strings.TrimSpace(t.Name))] = t.ID
		}
		if wantTariffs {
			for _, t := range b.Tariffs {
				name := strings.TrimSpace(t.Name)
				if name == "" {
					res.Tariffs.Skipped++
					res.Warnings = append(res.Warnings, "tariff with empty name skipped")
					continue
				}
				key := strings.ToLower(name)
				if _, exists := tariffByName[key]; exists {
					res.Tariffs.Skipped++
					continue
				}
				if !dryRun {
					reset := t.ResetStrategy
					if reset == "" {
						reset = "no_reset"
					}
					var onSale int64
					if t.OnSale {
						onSale = 1
					}
					created, err := q.CreateTariff(ctx, db.CreateTariffParams{
						Name:          name,
						TrafficLimit:  ptrToNullInt64(t.TrafficLimit),
						DurationDays:  t.DurationDays,
						DeviceLimit:   ptrToNullInt64(t.DeviceLimit),
						ResetStrategy: reset,
						PriceLabel:    t.PriceLabel,
						Sort:          t.Sort,
						CreatedAt:     now,
						BillingDay:    ptrToNullInt64(t.BillingDay),
						PriceStars:    ptrToNullInt64(t.PriceStars),
						PriceRub:      ptrToNullInt64(t.PriceRub),
						OnSale:        onSale,
						SpeedLimit:    ptrToNullInt64(t.SpeedLimit),
						Description:   t.Description,
					})
					if err != nil {
						return fmt.Errorf("create tariff %q: %w", name, err)
					}
					tariffByName[key] = created.ID
				} else {
					tariffByName[key] = -1
				}
				res.Tariffs.Created++
			}
		}

		// 2. Nodes
		existingNodes, err := q.ListNodes(ctx)
		if err != nil {
			return err
		}
		nodeByName := make(map[string]int64, len(existingNodes))
		nodeByAddr := make(map[string]int64, len(existingNodes))
		hasLocal := false
		for _, n := range existingNodes {
			nodeByName[strings.ToLower(strings.TrimSpace(n.Name))] = n.ID
			if addr := strings.TrimSpace(n.Address); addr != "" {
				nodeByAddr[strings.ToLower(addr)] = n.ID
			}
			if n.ID == store.LocalNode {
				hasLocal = true
			}
		}
		if wantNodes {
			for _, n := range b.Nodes {
				name := strings.TrimSpace(n.Name)
				if name == "" {
					res.Nodes.Skipped++
					res.Warnings = append(res.Warnings, "node with empty name skipped")
					continue
				}
				if n.IsLocal && hasLocal {
					nodeByName[strings.ToLower(name)] = store.LocalNode
					res.Nodes.Skipped++
					continue
				}
				nameKey := strings.ToLower(name)
				addrKey := strings.ToLower(strings.TrimSpace(n.Address))
				if _, exists := nodeByName[nameKey]; exists {
					res.Nodes.Skipped++
					continue
				}
				if addrKey != "" {
					if _, exists := nodeByAddr[addrKey]; exists {
						res.Nodes.Skipped++
						continue
					}
				}
				if !dryRun {
					created, err := q.CreateNode(ctx, db.CreateNodeParams{
						Name:       name,
						Address:    strings.TrimSpace(n.Address),
						PublicHost: strings.TrimSpace(n.PublicHost),
						Domain:     strings.TrimSpace(n.Domain),
						CertSha256: strings.TrimSpace(n.CertSha256),
						CreatedAt:  now,
						UpdatedAt:  now,
					})
					if err != nil {
						return fmt.Errorf("create node %q: %w", name, err)
					}
					nodeByName[nameKey] = created.ID
					if addrKey != "" {
						nodeByAddr[addrKey] = created.ID
					}
				} else {
					nodeByName[nameKey] = -1
				}
				res.Nodes.Created++
			}
		}

		// 3. Inbounds
		if wantInbounds {
			existingInbounds, err := q.ListInbounds(ctx)
			if err != nil {
				return err
			}
			type ibKey struct {
				nodeID int64
				name   string
			}
			inboundExists := make(map[ibKey]bool, len(existingInbounds))
			for _, ib := range existingInbounds {
				inboundExists[ibKey{nodeID: ib.NodeID, name: strings.ToLower(strings.TrimSpace(ib.Name))}] = true
			}
			for _, ib := range b.Inbounds {
				name := strings.TrimSpace(ib.Name)
				if name == "" || strings.TrimSpace(ib.Preset) == "" || strings.TrimSpace(ib.Port) == "" {
					res.Inbounds.Skipped++
					res.Warnings = append(res.Warnings, fmt.Sprintf("inbound %q skipped: missing name, preset, or port", name))
					continue
				}
				var nodeID int64
				if ib.NodeIsLocal && hasLocal {
					nodeID = store.LocalNode
				} else if id, ok := nodeByName[strings.ToLower(strings.TrimSpace(ib.NodeName))]; ok {
					nodeID = id
				} else if hasLocal {
					nodeID = store.LocalNode
					res.Warnings = append(res.Warnings, fmt.Sprintf("inbound %q: node %q not found, attached to local node", name, ib.NodeName))
				} else {
					res.Inbounds.Skipped++
					res.Warnings = append(res.Warnings, fmt.Sprintf("inbound %q skipped: node %q not found", name, ib.NodeName))
					continue
				}
				k := ibKey{nodeID: nodeID, name: strings.ToLower(name)}
				if inboundExists[k] {
					res.Inbounds.Skipped++
					continue
				}
				if !dryRun {
					if _, err := q.CreateInbound(ctx, db.CreateInboundParams{
						NodeID:    nodeID,
						Name:      name,
						Preset:    strings.TrimSpace(ib.Preset),
						Port:      strings.TrimSpace(ib.Port),
						Config:    ib.Config,
						CreatedAt: now,
						UpdatedAt: now,
					}); err != nil {
						return fmt.Errorf("create inbound %q: %w", name, err)
					}
				}
				inboundExists[k] = true
				res.Inbounds.Created++
			}
		}

		// 4. Users
		if wantUsers {
			existingUsers, err := q.ListUsers(ctx)
			if err != nil {
				return err
			}
			userByToken := make(map[string]bool, len(existingUsers))
			userByName := make(map[string]bool, len(existingUsers))
			for _, u := range existingUsers {
				if u.SubToken != "" {
					userByToken[u.SubToken] = true
				}
				userByName[strings.ToLower(strings.TrimSpace(u.Name))] = true
			}
			for _, u := range b.Users {
				name := strings.TrimSpace(u.Name)
				if name == "" {
					res.Users.Skipped++
					res.Warnings = append(res.Warnings, "user with empty name skipped")
					continue
				}
				token := strings.TrimSpace(u.SubToken)
				if (token != "" && userByToken[token]) || userByName[strings.ToLower(name)] {
					res.Users.Skipped++
					continue
				}
				if token == "" {
					var err error
					token, err = generateSubToken()
					if err != nil {
						return err
					}
				}
				var tariffID sql.NullInt64
				if tn := strings.ToLower(strings.TrimSpace(u.TariffName)); tn != "" {
					if id, ok := tariffByName[tn]; ok && id > 0 {
						tariffID = sql.NullInt64{Int64: id, Valid: true}
					}
				}
				reset := u.ResetStrategy
				if reset == "" {
					reset = "no_reset"
				}
				periodStart := u.PeriodStart
				if periodStart == 0 {
					periodStart = now
				}
				if !dryRun {
					if _, err := q.CreateUser(ctx, db.CreateUserParams{
						Name:          name,
						Contact:       u.Contact,
						Note:          u.Note,
						Tags:          u.Tags,
						TariffID:      tariffID,
						TrafficLimit:  ptrToNullInt64(u.TrafficLimit),
						DeviceLimit:   ptrToNullInt64(u.DeviceLimit),
						ResetStrategy: reset,
						PeriodDays:    u.PeriodDays,
						PeriodStart:   periodStart,
						ExpiresAt:     ptrToNullInt64(u.ExpiresAt),
						SubToken:      token,
						SlotID:        sql.NullInt64{},
						CreatedAt:     now,
						UpdatedAt:     now,
						BillingDay:    ptrToNullInt64(u.BillingDay),
						Source:        u.Source,
						SpeedLimit:    ptrToNullInt64(u.SpeedLimit),
					}); err != nil {
						return fmt.Errorf("create user %q: %w", name, err)
					}
				}
				userByToken[token] = true
				userByName[strings.ToLower(name)] = true
				res.Users.Created++
			}
		}

		// 5. Settings
		if wantSettings {
			for k, v := range b.Settings {
				k = strings.TrimSpace(k)
				if k == "" || blockedExportSettings[k] {
					res.Settings.Skipped++
					continue
				}
				_, err := q.GetSetting(ctx, k)
				exists := err == nil
				if err != nil && err != sql.ErrNoRows {
					return err
				}
				if exists && !overwrite {
					res.Settings.Skipped++
					continue
				}
				if !dryRun {
					if err := q.SetSetting(ctx, db.SetSettingParams{Key: k, Value: v}); err != nil {
						return fmt.Errorf("set setting %q: %w", k, err)
					}
				}
				if exists {
					res.Settings.Updated++
				} else {
					res.Settings.Created++
				}
			}
		}

		return nil
	}

	if dryRun {
		if err := apply(h.d.Store.Q); err != nil {
			return nil, err
		}
	} else {
		if err := h.d.Store.Tx(ctx, apply); err != nil {
			return nil, err
		}
		h.audit(ctx, sessionOf(ctx).AdminID, "data.import", "settings", "", map[string]any{
			"tariffs":  res.Tariffs.Created,
			"nodes":    res.Nodes.Created,
			"inbounds": res.Inbounds.Created,
			"users":    res.Users.Created,
			"settings": res.Settings.Created + res.Settings.Updated,
		})
	}

	return &importDataOutput{Body: res}, nil
}
