package budget

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"henukit.dev/library"
)

type batch struct {
	dir       string
	db        *pgxpool.Pool
	originals [8]string
}
type transfer struct{ Objects, Read, Written int }

func (l *lab) materials(t *testing.T) *batch {
	b := &batch{dir: l.dir, db: l.database(t, "batch", "services/library")}
	for i := range b.originals {
		b.originals[i] = filepath.Join(l.dir, fmt.Sprintf("source-%d", i))
		must(t, os.WriteFile(b.originals[i], bytes.Repeat([]byte{byte(i)}, assetBytes), 0600))
	}
	return b
}

// Only JSON primitives from this file are encoded. No external repository or
// object endpoint is contacted. The repository string is a Library schema field.
type fields = map[string]any

func encodeJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func (s objectStore) PresignGet(context.Context, string, string, string, time.Duration) (library.SignedDownload, error) {
	return library.SignedDownload{}, errors.New("batch grants disabled")
}

func (b *batch) run(ctx context.Context, seq int) (transfer, error) {
	var io transfer
	var assets []fields
	for i, src := range b.originals {
		if err := ctx.Err(); err != nil {
			return io, err
		}
		raw, err := os.ReadFile(src)
		if err != nil {
			return io, err
		}
		io.Read += len(raw)
		if len(raw) != assetBytes {
			return io, errors.New("incomplete source")
		}
		candidate := src + ".candidate"
		if err = os.WriteFile(candidate, raw, 0600); err != nil {
			return io, err
		}
		io.Written += len(raw)
		title := fmt.Sprintf("sample-%d.pdf", i)
		assets = append(assets, fields{"title": title, "publicPath": "materials/" + title, "role": "复习讲义", "bytes": len(raw), "sha256": digest(raw)})
	}
	manifest := encodeJSON(fields{"version": 1, "generatedAt": "2026-12-19T00:00:00Z", "subjects": []fields{{"name": "Synthetic", "assets": assets}}})
	hash := digest(manifest)
	source := digest([]byte(fmt.Sprint(seq)))[:40]
	id := source + "-" + hash[:16]
	inventory := digest(encodeJSON(assets))
	receipt := encodeJSON(fields{"version": 1, "release_id": id, "manifest_sha256": hash, "tree_sha256": inventory, "inventory_sha256": inventory,
		"source":          fields{"repository": "https://github.com/jry21223/HENU-Final-Review.git", "ref": "refs/heads/main", "sha": source},
		"reviewed_assets": len(assets), "slides": fields{"status": "disabled", "source_slide_assets": 0}})
	index := fmt.Sprintf("{\n  \"version\": 1,\n  \"release_id\": %q,\n  \"assets\": []\n}\n", id)
	bundle := library.PublicReleaseActivation{Version: 1, ReleaseID: id, ManifestJSON: manifest, SealedReceiptJSON: receipt,
		Derived: library.PublicReleaseDerivedArtifacts{ReleaseID: id, SlidesSHA256: digest([]byte("[]\n")), IndexSHA256: digest([]byte(index))}}
	store := objectStore{}
	var committed []fields
	for i, src := range b.originals {
		if err := ctx.Err(); err != nil {
			return io, err
		}
		raw, err := os.ReadFile(src + ".candidate")
		if err != nil {
			return io, err
		}
		io.Read += len(raw)
		sha := digest(raw)
		if sha != assets[i]["sha256"] {
			return io, errors.New("candidate changed")
		}
		path := assets[i]["publicPath"].(string)
		key := "releases/" + id + "/receipts/" + digest(receipt) + "/objects/" + sha + "/" + path
		version := "v-" + sha[:16]
		file := src + "." + id
		if err = os.WriteFile(file, raw, 0600); err != nil {
			return io, err
		}
		io.Written += len(raw)
		store[key] = file
		bundle.Objects = append(bundle.Objects, library.PublicReleaseObject{PublicPath: path, ObjectKey: key, ObjectVersionID: version})
		committed = append(committed, fields{"public_path": path, "sha256": sha, "bytes": len(raw), "object_key": key, "object_version_id": version})
	}
	bundle.ReleaseCommitJSON = encodeJSON(fields{"version": 1, "state": "release_committed_not_activated", "release_id": id, "receipt_sha256": digest(receipt),
		"manifest_sha256": hash, "tree_sha256": inventory, "inventory_sha256": inventory, "asset_count": len(assets), "assets": committed})
	result, err := library.ActivatePublicRelease(ctx, b.db, store, bundle, time.Now)
	if err != nil {
		return io, err
	}
	if result.Replayed || result.MaterialCount != len(assets) {
		return io, errors.New("missing fresh full activation")
	}
	io.Objects = result.MaterialCount
	io.Read += io.Objects * assetBytes // Head re-reads and hashes each exact version.
	return io, nil
}
