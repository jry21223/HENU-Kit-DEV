// Package librarydownload is Portal Gateway's narrow anonymous download-start
// client for the Library owner. It accepts no browser-selected storage input.
package librarydownload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"henukit.dev/portal-gateway/internal/serviceauth"
)

// Match the encoded owner response budget checked before expanded releases
// are activated. The catalog is read and decoded in memory.
const maxCatalogBodyBytes = 4 << 20

// A type-count envelope is a few hundred bytes; anything near this bound is
// not a counts response.
const maxTypeCountsBodyBytes = 64 << 10

// Match the Library activation limit for the complete catalog and its counts.
const maxPublicMaterials = 1000

const PublicOSSHost = "henukit.oss-cn-beijing.aliyuncs.com"

var publicMaterialTypes = []string{"handout", "exam", "slides", "exercise", "answer", "note", "textbook"}

// PublicMaterialTypes returns the material types the public catalog knows.
func PublicMaterialTypes() []string {
	return slices.Clone(publicMaterialTypes)
}

var (
	materialIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	releaseIDPattern  = regexp.MustCompile(`^[a-f0-9]{40}-[a-f0-9]{16}$`)
	ownerUUIDPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	ErrBadRequest     = errors.New("invalid Library download request")
	ErrNotFound       = errors.New("Library material is unavailable")
	ErrUnavailable    = errors.New("Library download owner is unavailable")
	ErrInvalid        = errors.New("Library download owner returned an invalid capability")
)

type MaterialAttribution struct {
	Authors    []string `json:"authors,omitempty"`
	Collectors []string `json:"collectors,omitempty"`
}

func (a *MaterialAttribution) Empty() bool {
	return a == nil || (len(a.Authors) == 0 && len(a.Collectors) == 0)
}

type PublicMaterial struct {
	ID                string               `json:"id"`
	Type              string               `json:"type"`
	Subject           string               `json:"subject"`
	Title             string               `json:"title"`
	Role              string               `json:"role"`
	FileName          string               `json:"file_name"`
	FileSize          int64                `json:"file_size"`
	Downloads         int64                `json:"downloads"`
	DownloadAvailable bool                 `json:"download_available"`
	CoverURL          string               `json:"cover_url,omitempty"`
	Intro             string               `json:"intro,omitempty"`
	Tags              []string             `json:"tags,omitempty"`
	Attribution       *MaterialAttribution `json:"attribution,omitempty"`
}

type Catalog struct {
	ReleaseID      *string          `json:"release_id"`
	Materials      []PublicMaterial `json:"materials"`
	MaterialCount  int64            `json:"material_count"`
	DownloadStarts int64            `json:"download_starts"`
	CountingSince  *time.Time
	AsOf           time.Time
}

// TypeCounts are the active public catalog's per-type totals, read without
// listing the catalog. ByType names every public material type.
type TypeCounts struct {
	ReleaseID     *string
	MaterialCount int64
	ByType        map[string]int64
	AsOf          time.Time
}

type Grant struct {
	DownloadStartID string
	Method          string
	Location        string
	ExpiresAt       time.Time
}

type Client struct {
	baseURL      string
	httpClient   *http.Client
	streamClient *http.Client
	signer       *serviceauth.Signer
	now          func() time.Time
}

func NewClient(baseURL, clientID, clientSecret, keyID string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(clientID) == "" || len(clientSecret) < 32 || strings.TrimSpace(keyID) == "" {
		return nil, errors.New("invalid Library download client configuration")
	}
	noRedirect := func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	var streamTransport http.RoundTripper
	if baseTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := baseTransport.Clone()
		cloned.ResponseHeaderTimeout = 15 * time.Second
		streamTransport = cloned
	}
	return &Client{
		baseURL: strings.TrimRight(parsed.String(), "/"),
		httpClient: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: noRedirect,
		},
		streamClient: &http.Client{
			Transport:     streamTransport,
			CheckRedirect: noRedirect,
		},
		signer: serviceauth.NewSigner(clientID, clientSecret, keyID),
		now:    time.Now,
	}, nil
}

func (c *Client) Start(ctx context.Context, materialID, requestID string) (Grant, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !materialIDPattern.MatchString(materialID) || strings.TrimSpace(requestID) == "" {
		return Grant{}, ErrBadRequest
	}
	path := "/api/v1/public-materials/" + materialID + "/download-starts"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, nil)
	if err != nil {
		return Grant{}, ErrUnavailable
	}
	request.Header.Set("X-Request-Id", requestID)
	if err := c.signer.Sign(request); err != nil {
		return Grant{}, ErrUnavailable
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return Grant{}, ErrUnavailable
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusCreated:
	case http.StatusBadRequest:
		return Grant{}, ErrBadRequest
	case http.StatusNotFound, http.StatusGone:
		return Grant{}, ErrNotFound
	case http.StatusConflict:
		return Grant{}, ErrUnavailable
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return Grant{}, fmt.Errorf("Library download owner status %d: %w", response.StatusCode, ErrUnavailable)
	}

	var envelope struct {
		Data struct {
			DownloadStartID string `json:"download_start_id"`
			Method          string `json:"method"`
			Location        string `json:"location"`
			ExpiresAt       string `json:"expires_at"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		return Grant{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" || strings.TrimSpace(envelope.Data.DownloadStartID) == "" || envelope.Data.Method != http.MethodGet {
		return Grant{}, ErrInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return Grant{}, ErrInvalid
	}
	expiresAt, err := time.Parse(time.RFC3339, envelope.Data.ExpiresAt)
	if err != nil {
		return Grant{}, ErrInvalid
	}
	now := c.now().UTC()
	if !expiresAt.After(now) || expiresAt.After(now.Add(60*time.Second)) {
		return Grant{}, ErrInvalid
	}
	location, err := url.Parse(envelope.Data.Location)
	if err != nil || location.Scheme != "https" || location.Host != PublicOSSHost || location.User != nil || location.Fragment != "" || location.RawQuery == "" || location.Path == "" {
		return Grant{}, ErrInvalid
	}
	query, err := url.ParseQuery(location.RawQuery)
	if err != nil {
		return Grant{}, ErrInvalid
	}
	allowed := map[string]bool{
		"versionId": true, "response-cache-control": true, "response-content-disposition": true,
		"x-oss-credential": true, "x-oss-date": true, "x-oss-expires": true,
		"x-oss-security-token": true, "x-oss-signature": true, "x-oss-signature-version": true,
	}
	for name := range query {
		if !allowed[name] {
			return Grant{}, ErrInvalid
		}
	}
	requireSingle := func(name string) (string, bool) {
		values, ok := query[name]
		returnValue := ""
		if len(values) == 1 {
			returnValue = values[0]
		}
		return returnValue, ok && len(values) == 1 && strings.TrimSpace(returnValue) != ""
	}
	for _, name := range []string{"versionId", "x-oss-signature", "x-oss-security-token", "x-oss-credential"} {
		if name == "x-oss-security-token" && !query.Has(name) && staticGrantsEnabled() {
			continue
		}
		if _, ok := requireSingle(name); !ok {
			return Grant{}, ErrInvalid
		}
	}
	if signatureVersion, ok := requireSingle("x-oss-signature-version"); !ok || signatureVersion != "OSS4-HMAC-SHA256" {
		return Grant{}, ErrInvalid
	}
	if cacheControl, ok := requireSingle("response-cache-control"); !ok || cacheControl != "private, no-store" {
		return Grant{}, ErrInvalid
	}
	disposition, ok := requireSingle("response-content-disposition")
	if !ok || !safeAttachmentDisposition(disposition) {
		return Grant{}, ErrInvalid
	}
	expiresSecondsRaw, ok := requireSingle("x-oss-expires")
	if !ok {
		return Grant{}, ErrInvalid
	}
	expiresSeconds, err := strconv.Atoi(expiresSecondsRaw)
	if err != nil || expiresSeconds < 1 || expiresSeconds > 60 {
		return Grant{}, ErrInvalid
	}
	signedAtRaw, ok := requireSingle("x-oss-date")
	if !ok {
		return Grant{}, ErrInvalid
	}
	signedAt, err := time.Parse("20060102T150405Z", signedAtRaw)
	if err != nil {
		return Grant{}, ErrInvalid
	}
	queryExpiresAt := signedAt.Add(time.Duration(expiresSeconds) * time.Second)
	if signedAt.After(now.Add(5*time.Second)) || !queryExpiresAt.After(now) || queryExpiresAt.After(now.Add(60*time.Second)) || !queryExpiresAt.Equal(expiresAt) {
		return Grant{}, ErrInvalid
	}
	return Grant{DownloadStartID: envelope.Data.DownloadStartID, Method: envelope.Data.Method, Location: location.String(), ExpiresAt: expiresAt}, nil
}

// Catalog reads one complete active public-material snapshot and its ledger
// aggregates. It never accepts browser filters or storage coordinates.
func (c *Client) Catalog(ctx context.Context, requestID string) (Catalog, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || strings.TrimSpace(requestID) == "" {
		return Catalog{}, ErrBadRequest
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/public-materials", nil)
	if err != nil {
		return Catalog{}, ErrUnavailable
	}
	request.Header.Set("X-Request-Id", requestID)
	if err := c.signer.Sign(request); err != nil {
		return Catalog{}, ErrUnavailable
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return Catalog{}, ErrUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return Catalog{}, ErrUnavailable
	}

	var envelope struct {
		Data struct {
			ReleaseID      *string          `json:"release_id"`
			Materials      []PublicMaterial `json:"materials"`
			MaterialCount  int64            `json:"material_count"`
			DownloadStarts int64            `json:"download_starts"`
			CountingSince  *string          `json:"counting_since"`
			AsOf           string           `json:"as_of"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCatalogBodyBytes+1))
	if err != nil || len(body) > maxCatalogBodyBytes {
		return Catalog{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" {
		return Catalog{}, ErrInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return Catalog{}, ErrInvalid
	}
	asOf, err := time.Parse(time.RFC3339, envelope.Data.AsOf)
	if err != nil || envelope.Data.MaterialCount < 0 || envelope.Data.DownloadStarts < 0 || envelope.Data.MaterialCount != int64(len(envelope.Data.Materials)) || len(envelope.Data.Materials) > maxPublicMaterials {
		return Catalog{}, ErrInvalid
	}
	var countingSince *time.Time
	if envelope.Data.CountingSince != nil {
		parsed, parseErr := time.Parse(time.RFC3339, *envelope.Data.CountingSince)
		if parseErr != nil || asOf.Before(parsed) {
			return Catalog{}, ErrInvalid
		}
		countingSince = &parsed
	}
	if envelope.Data.ReleaseID == nil {
		if len(envelope.Data.Materials) != 0 {
			return Catalog{}, ErrInvalid
		}
	} else if !releaseIDPattern.MatchString(*envelope.Data.ReleaseID) {
		return Catalog{}, ErrInvalid
	}
	seen := make(map[string]struct{}, len(envelope.Data.Materials))
	for _, material := range envelope.Data.Materials {
		if !validPublicMaterial(material) {
			return Catalog{}, ErrInvalid
		}
		if _, duplicate := seen[material.ID]; duplicate {
			return Catalog{}, ErrInvalid
		}
		seen[material.ID] = struct{}{}
	}
	return Catalog{
		ReleaseID: envelope.Data.ReleaseID, Materials: envelope.Data.Materials,
		MaterialCount: envelope.Data.MaterialCount, DownloadStarts: envelope.Data.DownloadStarts,
		CountingSince: countingSince, AsOf: asOf,
	}, nil
}

// TypeCounts reads the active public catalog's per-type totals. The owner must
// give an integer for every known type and nothing else, and the totals must
// add up; anything else is an invalid owner response, never a partial count.
func (c *Client) TypeCounts(ctx context.Context, requestID string) (TypeCounts, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || strings.TrimSpace(requestID) == "" {
		return TypeCounts{}, ErrBadRequest
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/public-materials/type-counts", nil)
	if err != nil {
		return TypeCounts{}, ErrUnavailable
	}
	request.Header.Set("X-Request-Id", requestID)
	if err := c.signer.Sign(request); err != nil {
		return TypeCounts{}, ErrUnavailable
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return TypeCounts{}, ErrUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return TypeCounts{}, ErrUnavailable
	}

	var envelope struct {
		Data struct {
			ReleaseID     *string           `json:"release_id"`
			MaterialCount *int64            `json:"material_count"`
			TypeCounts    map[string]*int64 `json:"type_counts"`
			AsOf          string            `json:"as_of"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxTypeCountsBodyBytes+1))
	if err != nil || len(body) > maxTypeCountsBodyBytes {
		return TypeCounts{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" {
		return TypeCounts{}, ErrInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return TypeCounts{}, ErrInvalid
	}
	asOf, err := time.Parse(time.RFC3339, envelope.Data.AsOf)
	materialCount := envelope.Data.MaterialCount
	if err != nil || materialCount == nil || *materialCount < 0 || *materialCount > maxPublicMaterials || len(envelope.Data.TypeCounts) != len(publicMaterialTypes) {
		return TypeCounts{}, ErrInvalid
	}
	if envelope.Data.ReleaseID == nil {
		if *materialCount != 0 {
			return TypeCounts{}, ErrInvalid
		}
	} else if !releaseIDPattern.MatchString(*envelope.Data.ReleaseID) {
		return TypeCounts{}, ErrInvalid
	}
	byType := make(map[string]int64, len(publicMaterialTypes))
	var total int64
	for _, materialType := range publicMaterialTypes {
		// The per-type bound also keeps the sum below from overflowing.
		count := envelope.Data.TypeCounts[materialType]
		if count == nil || *count < 0 || *count > maxPublicMaterials {
			return TypeCounts{}, ErrInvalid
		}
		byType[materialType] = *count
		total += *count
	}
	if total != *materialCount {
		return TypeCounts{}, ErrInvalid
	}
	return TypeCounts{ReleaseID: envelope.Data.ReleaseID, MaterialCount: total, ByType: byType, AsOf: asOf}, nil
}

func validPublicMaterial(material PublicMaterial) bool {
	if !ownerUUIDPattern.MatchString(material.ID) || !slices.Contains(publicMaterialTypes, material.Type) || material.FileSize < 0 || material.Downloads < 0 || !material.DownloadAvailable {
		return false
	}
	for _, value := range []string{material.Subject, material.Title, material.Role, material.FileName} {
		if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value || len(value) > 255 {
			return false
		}
		for _, char := range value {
			if unicode.IsControl(char) {
				return false
			}
		}
	}
	if strings.ContainsAny(material.FileName, `/\\`) {
		return false
	}
	if !validMaterialIntro(material.Intro) {
		return false
	}
	if !validMaterialTags(material.Tags) {
		return false
	}
	if material.Attribution != nil && !validMaterialAttribution(*material.Attribution) {
		return false
	}
	return true
}

func validMaterialIntro(intro string) bool {
	if intro == "" {
		return true
	}
	if !utf8.ValidString(intro) || strings.TrimSpace(intro) != intro || utf8.RuneCountInString(intro) > 300 {
		return false
	}
	for _, char := range intro {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

func validMaterialTags(tags []string) bool {
	if len(tags) > 8 {
		return false
	}
	for _, tag := range tags {
		if !utf8.ValidString(tag) || strings.TrimSpace(tag) == "" || strings.TrimSpace(tag) != tag || utf8.RuneCountInString(tag) > 24 {
			return false
		}
		for _, char := range tag {
			if unicode.IsControl(char) {
				return false
			}
		}
	}
	return true
}

func validMaterialAttribution(attribution MaterialAttribution) bool {
	if len(attribution.Authors) > 20 || len(attribution.Collectors) > 20 {
		return false
	}
	for _, list := range [][]string{attribution.Authors, attribution.Collectors} {
		for _, item := range list {
			if !utf8.ValidString(item) || strings.TrimSpace(item) == "" || strings.TrimSpace(item) != item || utf8.RuneCountInString(item) > 80 {
				return false
			}
			for _, char := range item {
				if unicode.IsControl(char) {
					return false
				}
			}
		}
	}
	return true
}

func safeAttachmentDisposition(value string) bool {
	mediaType, parameters, err := mime.ParseMediaType(value)
	if err != nil || !strings.EqualFold(mediaType, "attachment") {
		return false
	}
	fileName := parameters["filename"]
	if fileName == "" || len(fileName) > 255 || strings.TrimSpace(fileName) != fileName || strings.ContainsAny(fileName, `/\`) {
		return false
	}
	for _, char := range fileName {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}
