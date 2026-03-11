// Copyright (c) Microsoft Corporation.
// Licensed under the MIT License.

package viewer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/Azure/azqr/internal/az"
	"github.com/Azure/azqr/internal/models"
	"github.com/Azure/azqr/internal/pipeline"
	jsonrenderer "github.com/Azure/azqr/internal/renderers/json"
	"github.com/Azure/azqr/internal/scanners"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/rs/zerolog/log"
)

// ScanStatus represents the current state of a scan operation.
type ScanStatus struct {
	State   string `json:"state"` // idle, running, completed, failed
	Message string `json:"message,omitempty"`
}

// ScanRequest is the JSON body for POST /api/scan.
type ScanRequest struct {
	Subscriptions  []string `json:"subscriptions"`
	ResourceGroups []string `json:"resourceGroups,omitempty"`
	Stages         []string `json:"stages,omitempty"`
	Mask           bool     `json:"mask"`
}

// CredentialRequest is the JSON body for POST /api/credentials.
type CredentialRequest struct {
	TenantID     string `json:"tenantId"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// CredentialStatus is the response for GET /api/credentials/status.
type CredentialStatus struct {
	Authenticated bool   `json:"authenticated"`
	TenantID      string `json:"tenantId,omitempty"`
	ClientID      string `json:"clientId,omitempty"`
}

// ScanManager coordinates running scans from the web UI.
type ScanManager struct {
	mu     sync.Mutex
	status ScanStatus
	ds     *DataStore // mutable – replaced after each scan

	cred          azcore.TokenCredential
	clientOptions *arm.ClientOptions
	tenantID      string // for status display
	clientID      string // for status display
}

// NewScanManager creates a ScanManager with no credentials – the user will
// provide them through the web UI.
func NewScanManager() *ScanManager {
	return &ScanManager{
		status:        ScanStatus{State: "idle"},
		ds:            &DataStore{Data: map[string][]map[string]string{}},
		clientOptions: az.NewDefaultClientOptions(),
	}
}

// SetCredentials authenticates with the provided service principal.
func (sm *ScanManager) SetCredentials(req CredentialRequest) error {
	opts := azcore.ClientOptions{Cloud: az.GetCloudConfiguration()}
	cred, err := azidentity.NewClientSecretCredential(
		req.TenantID, req.ClientID, req.ClientSecret,
		&azidentity.ClientSecretCredentialOptions{ClientOptions: opts},
	)
	if err != nil {
		return fmt.Errorf("invalid credentials: %w", err)
	}

	sm.mu.Lock()
	sm.cred = cred
	sm.tenantID = req.TenantID
	sm.clientID = req.ClientID
	sm.mu.Unlock()

	log.Info().Str("tenantId", req.TenantID).Str("clientId", req.ClientID).Msg("Azure credentials set via web UI")
	return nil
}

// IsAuthenticated returns true if credentials have been set.
func (sm *ScanManager) IsAuthenticated() bool {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return sm.cred != nil
}

// credentialStatus returns the current credential state.
func (sm *ScanManager) credentialStatus() CredentialStatus {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return CredentialStatus{
		Authenticated: sm.cred != nil,
		TenantID:      sm.tenantID,
		ClientID:      sm.clientID,
	}
}

// ensureCredentials returns an error if credentials are not available.
func (sm *ScanManager) ensureCredentials() error {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.cred == nil {
		return fmt.Errorf("not authenticated – provide credentials first")
	}
	return nil
}

// Status returns the current scan status (thread-safe).
func (sm *ScanManager) Status() ScanStatus {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return sm.status
}

// DataStore returns the current DataStore (thread-safe read).
func (sm *ScanManager) DataStore() *DataStore {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return sm.ds
}

// RunScan executes a scan in the background and populates the DataStore.
func (sm *ScanManager) RunScan(req ScanRequest) {
	sm.mu.Lock()
	if sm.status.State == "running" {
		sm.mu.Unlock()
		return
	}
	sm.status = ScanStatus{State: "running", Message: "Initializing scan..."}
	sm.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Error().Msgf("scan panic: %v", r)
				sm.mu.Lock()
				sm.status = ScanStatus{State: "failed", Message: "internal error"}
				sm.mu.Unlock()
			}
		}()

		sm.mu.Lock()
		sm.status = ScanStatus{State: "running", Message: "Scanning Azure resources..."}
		sm.mu.Unlock()

		// Build scan params
		args := models.ScanArgs{
			Subscriptions:  req.Subscriptions,
			ResourceGroups: req.ResourceGroups,
			Stages:         req.Stages,
			Mask:           &req.Mask,
		}
		params := models.NewScanParamsWithDefaults(args)
		// Disable file output – we only need in-memory data
		params.Xlsx = false
		params.Json = false
		params.Csv = false
		params.Stdout = false
		params.OutputName = "azqr_web"

		scanner := pipeline.Scanner{}
		reportData := scanner.Scan(params)

		// Convert ReportData to JSON string, then load into a DataStore
		reportJSON := jsonrenderer.CreateJsonOutput(reportData)

		ds, err := LoadDataStoreFromJSON([]byte(reportJSON))
		if err != nil {
			log.Error().Err(err).Msg("failed to load scan results into datastore")
			sm.mu.Lock()
			sm.status = ScanStatus{State: "failed", Message: err.Error()}
			sm.mu.Unlock()
			return
		}

		sm.mu.Lock()
		sm.ds = ds
		sm.status = ScanStatus{State: "completed", Message: "Scan completed successfully"}
		sm.mu.Unlock()

		log.Info().Msg("Web scan completed – results available in dashboard")
	}()
}

// ListAvailableSubscriptions returns Azure subscriptions the current credential can access.
func (sm *ScanManager) ListAvailableSubscriptions() (map[string]string, error) {
	if err := sm.ensureCredentials(); err != nil {
		return nil, err
	}
	ctx := context.Background()
	disc := scanners.SubcriptionDiscovery{}
	noFilters := models.LoadFilters("", []string{})
	return disc.ListSubscriptions(ctx, sm.cred, []string{}, noFilters, sm.clientOptions), nil
}

// RegisterScanRoutes adds scan-related API endpoints to the mux.
func RegisterScanRoutes(mux *http.ServeMux, sm *ScanManager) {
	// POST /api/credentials – set Azure service principal credentials
	mux.HandleFunc("/api/credentials", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req CredentialRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if req.TenantID == "" || req.ClientID == "" || req.ClientSecret == "" {
			http.Error(w, "tenantId, clientId, and clientSecret are required", http.StatusBadRequest)
			return
		}
		if err := sm.SetCredentials(req); err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		writeJSON(w, sm.credentialStatus())
	})

	// GET /api/credentials/status – check authentication state
	mux.HandleFunc("/api/credentials/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, sm.credentialStatus())
	})

	// GET /api/subscriptions – list available Azure subscriptions
	mux.HandleFunc("/api/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		subs, err := sm.ListAvailableSubscriptions()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		type sub struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		out := make([]sub, 0, len(subs))
		for id, name := range subs {
			out = append(out, sub{ID: id, Name: name})
		}
		writeJSON(w, out)
	})

	// POST /api/scan – trigger a new scan
	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, sm.Status())
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Check not already running
		if sm.Status().State == "running" {
			http.Error(w, "scan already running", http.StatusConflict)
			return
		}
		if err := sm.ensureCredentials(); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		var req ScanRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if len(req.Subscriptions) == 0 {
			http.Error(w, "at least one subscription is required", http.StatusBadRequest)
			return
		}
		sm.RunScan(req)
		writeJSON(w, sm.Status())
	})

	// GET /api/scan/status – poll scan status
	mux.HandleFunc("/api/scan/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, sm.Status())
	})
}

// LoadDataStoreFromJSON loads a DataStore from raw JSON bytes (reuses existing logic).
func LoadDataStoreFromJSON(data []byte) (*DataStore, error) {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	ds := &DataStore{Data: map[string][]map[string]string{}, Plugins: []PluginDataset{}}
	for k, v := range raw {
		if k == "externalPlugins" {
			// same plugin handling from loadJSONDataStore
			pluginsObj, ok := v.(map[string]interface{})
			if ok {
				for pluginName, pluginDataRaw := range pluginsObj {
					pluginObj, ok := pluginDataRaw.(map[string]interface{})
					if !ok {
						continue
					}
					dataArray, ok := pluginObj["data"].([]interface{})
					if !ok {
						continue
					}
					records := make([]map[string]string, 0, len(dataArray))
					for _, row := range dataArray {
						obj, ok := row.(map[string]interface{})
						if !ok {
							continue
						}
						rec := map[string]string{}
						for key, val := range obj {
							rec[key] = toString(val)
						}
						records = append(records, rec)
					}
					plugin := ds.createPluginDataset(pluginName, pluginObj, records, nil)
					ds.Plugins = append(ds.Plugins, plugin)
					ds.Data["plugin_"+pluginName] = records
				}
			}
			continue
		}
		arr, ok := v.([]interface{})
		if !ok {
			continue
		}
		records := make([]map[string]string, 0, len(arr))
		for _, row := range arr {
			obj, ok := row.(map[string]interface{})
			if !ok {
				continue
			}
			rec := map[string]string{}
			for key, val := range obj {
				rec[key] = toString(val)
			}
			records = append(records, rec)
		}
		ds.Data[k] = records
	}
	return ds, nil
}
