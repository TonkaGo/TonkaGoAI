package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Nodes that read and change objects, folders and documents with the rights of
// the flow owner.

func (b *aiBundle) nodeObjectGet(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "object_id")
	if err != nil {
		return nil, nil, err
	}
	obj, err := b.host.GetObject(ctx, s.access, id)
	if err != nil || obj == nil {
		return nil, nil, fmt.Errorf("object %d not found", id)
	}
	return map[string]any{"object": objectMap(obj)}, mainPort, nil
}

func (b *aiBundle) nodeObjectList(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	filter := bundle.ObjectFilter{ClassKey: p["class_key"], Query: p["query"], PerPage: boundedLimit(p["limit"], 20, 100)}
	if v := p["published"]; v == "true" || v == "false" {
		published := v == "true"
		filter.Published = &published
	}
	if v := parseID(p["parent_id"]); v > 0 {
		filter.ParentID = &v
	}
	if minutes, _ := strconv.Atoi(p["created_since_minutes"]); minutes > 0 {
		filter.CreatedSince = time.Now().Add(-time.Duration(minutes) * time.Minute)
	}
	page, err := b.host.ListObjects(ctx, s.access, filter)
	if err != nil {
		return nil, nil, err
	}
	items := make([]any, 0, len(page.Items))
	for i := range page.Items {
		items = append(items, objectMap(&page.Items[i]))
	}
	out := map[string]any{"items": items, "total": float64(page.Total), "message": fmt.Sprintf("%d objects found", page.Total)}
	if len(items) > 0 {
		out["first"] = items[0]
	}
	return out, mainPort, nil
}

func (b *aiBundle) nodeObjectCreate(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	data, err := jsonObjectParam(p, "data_json")
	if err != nil {
		return nil, nil, err
	}
	var parentID *int64
	if v := parseID(p["parent_id"]); v > 0 {
		parentID = &v
	} else if path := strings.TrimSpace(p["folder_path"]); path != "" {
		folder, err := b.host.EnsureFolder(ctx, s.access, path)
		if err != nil {
			return nil, nil, fmt.Errorf("folder %s: %w", path, err)
		}
		parentID = &folder
	}
	key := strings.TrimSpace(p["key"])
	if key == "" {
		return nil, nil, fmt.Errorf("key is missing")
	}
	created, err := b.host.CreateObject(ctx, s.access, bundle.NewObject{
		ParentID: parentID, Key: key, ClassKey: p["class_key"], Data: data, Published: p["published"] == "true",
	})
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"id": float64(created.ID), "key": created.Key, "path": created.Path,
		"message": fmt.Sprintf("Object %s created (ID %d)", created.Path, created.ID)}, mainPort, nil
}

func (b *aiBundle) nodeObjectUpdate(ctx context.Context, s *runState, node *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "object_id")
	if err != nil {
		return nil, nil, err
	}
	var data map[string]any
	merge := true
	if node.Type == "object.set_field" {
		field := strings.TrimSpace(p["field"])
		if field == "" {
			return nil, nil, fmt.Errorf("field is missing")
		}
		value, err := automation.ResolveValue(node.Params["value"], s.scope)
		if err != nil {
			return nil, nil, err
		}
		data = map[string]any{field: value}
	} else {
		data, err = jsonObjectParam(p, "data_json")
		if err != nil {
			return nil, nil, err
		}
		merge = p["merge"] != "false"
	}
	if merge {
		// The draft counts, and a variant keeps only its own values.
		state, err := b.savedObject(ctx, s.access, id)
		if err != nil {
			return nil, nil, err
		}
		merged := map[string]any{}
		maps.Copy(merged, state.Own)
		maps.Copy(merged, data)
		data = merged
	}
	if err := b.host.UpdateObject(ctx, s.access, id, data); err != nil {
		return nil, nil, err
	}
	return map[string]any{"id": float64(id), "message": fmt.Sprintf("Object %d saved", id)}, mainPort, nil
}

func (b *aiBundle) nodeObjectPublish(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "object_id")
	if err != nil {
		return nil, nil, err
	}
	if p["published"] == "false" {
		if err := b.host.UnpublishObject(ctx, s.access, id); err != nil {
			return nil, nil, err
		}
		return map[string]any{"message": fmt.Sprintf("Object %d unpublished", id)}, mainPort, nil
	}
	if err := b.host.PublishObject(ctx, s.access, id); err != nil {
		return nil, nil, err
	}
	return map[string]any{"message": fmt.Sprintf("Object %d published", id)}, mainPort, nil
}

func (b *aiBundle) nodeObjectDelete(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "object_id")
	if err != nil {
		return nil, nil, err
	}
	if err := b.host.DeleteObject(ctx, s.access, id); err != nil {
		return nil, nil, err
	}
	return map[string]any{"message": fmt.Sprintf("Object %d moved to the trash", id)}, mainPort, nil
}

func (b *aiBundle) nodeObjectTranslate(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "object_id")
	if err != nil {
		return nil, nil, err
	}
	_, changed, err := b.translateSavedObject(ctx, s.access, id)
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"changed": float64(changed), "message": fmt.Sprintf("%d fields translated", changed)}, mainPort, nil
}

func (b *aiBundle) nodeFolderEnsure(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	path := strings.TrimSpace(p["path"])
	if !strings.HasPrefix(path, "/") {
		return nil, nil, fmt.Errorf("path must start with /")
	}
	id, err := b.host.EnsureFolder(ctx, s.access, path)
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"id": float64(id), "path": path}, mainPort, nil
}

func (b *aiBundle) nodeDocumentGet(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "document_id")
	if err != nil {
		return nil, nil, err
	}
	doc, err := b.host.GetDocument(ctx, s.access, id)
	if err != nil || doc == nil {
		return nil, nil, fmt.Errorf("page %d not found", id)
	}
	editables, err := b.host.DocumentEditables(ctx, s.access, id)
	if err != nil {
		return nil, nil, err
	}
	list := make([]any, 0, len(editables))
	var text []string
	for _, e := range editables {
		list = append(list, map[string]any{"name": e.Name, "type": e.Type, "data": e.Data})
		switch e.Type {
		case "input", "text", "textarea", "wysiwyg":
			if t, ok := e.Data["text"].(string); ok && strings.TrimSpace(t) != "" {
				text = append(text, textutil.HTMLToText(t))
			}
		}
	}
	return map[string]any{"document": documentMap(doc), "editables": list, "text": strings.Join(text, "\n\n")}, mainPort, nil
}

func (b *aiBundle) nodeDocumentList(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	filter := bundle.DocumentFilter{Type: automation.DocumentType(p["type"]), PathPrefix: p["path_prefix"], Language: p["language"], Query: p["query"], PerPage: boundedLimit(p["limit"], 20, 200)}
	if v := p["published"]; v == "true" || v == "false" {
		published := v == "true"
		filter.Published = &published
	}
	if minutes, _ := strconv.Atoi(p["updated_since_minutes"]); minutes > 0 {
		filter.UpdatedSince = time.Now().Add(-time.Duration(minutes) * time.Minute)
	}
	page, err := b.host.ListDocuments(ctx, s.access, filter)
	if err != nil {
		return nil, nil, err
	}
	items := make([]any, 0, len(page.Items))
	for i := range page.Items {
		items = append(items, documentMap(&page.Items[i]))
	}
	out := map[string]any{"items": items, "total": float64(page.Total), "message": fmt.Sprintf("%d pages found", page.Total)}
	if len(items) > 0 {
		out["first"] = items[0]
	}
	return out, mainPort, nil
}

func (b *aiBundle) nodeDocumentCreate(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	key := strings.TrimSpace(p["key"])
	if key == "" {
		return nil, nil, fmt.Errorf("key is missing")
	}
	var parentID *int64
	if v := parseID(p["parent_id"]); v > 0 {
		parentID = &v
	}
	created, err := b.host.CreateDocument(ctx, s.access, bundle.NewDocument{
		ParentID: parentID, Key: key, Type: automation.DocumentType(textutil.FirstNonEmpty(p["type"], bundle.DocumentTypeDocument)),
		Template: p["template"], Language: p["language"], SeoTitle: p["seo_title"], NavName: p["nav_name"],
	})
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"id": float64(created.ID), "key": created.Key, "path": created.Path,
		"message": fmt.Sprintf("Page %s created (ID %d)", created.Path, created.ID)}
	if raw := strings.TrimSpace(p["editables_json"]); raw != "" {
		editables, err := parseEditableParams(raw)
		if err != nil {
			return nil, nil, err
		}
		if p["published"] == "true" {
			err = b.host.PublishDocument(ctx, s.access, created.ID, editables)
			out["message"] = fmt.Sprintf("Page %s created and published", created.Path)
		} else {
			err = b.host.SaveDocumentEditables(ctx, s.access, created.ID, editables)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return out, mainPort, nil
}

func (b *aiBundle) nodeDocumentUpdate(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "document_id")
	if err != nil {
		return nil, nil, err
	}
	var notes []string
	if raw := strings.TrimSpace(p["editables_json"]); raw != "" {
		editables, err := parseEditableParams(raw)
		if err != nil {
			return nil, nil, err
		}
		if p["published"] == "true" {
			err = b.host.PublishDocument(ctx, s.access, id, editables)
			notes = append(notes, "Content published")
		} else {
			err = b.host.SaveDocumentEditables(ctx, s.access, id, editables)
			notes = append(notes, "Content saved as draft")
		}
		if err != nil {
			return nil, nil, err
		}
	}
	if p["seo_title"] != "" || p["nav_name"] != "" {
		doc, err := b.host.GetDocument(ctx, s.access, id)
		if err != nil || doc == nil {
			return nil, nil, fmt.Errorf("page %d not found", id)
		}
		if err := b.host.UpdateDocumentSettings(ctx, s.access, id, textutil.FirstNonEmpty(p["seo_title"], doc.SeoTitle), textutil.FirstNonEmpty(p["nav_name"], doc.NavName)); err != nil {
			return nil, nil, err
		}
		notes = append(notes, "Settings saved")
	}
	if len(notes) == 0 {
		return nil, nil, fmt.Errorf("nothing to change (give content, SEO title or navigation name)")
	}
	return map[string]any{"id": float64(id), "message": fmt.Sprintf("Page %d: %s", id, strings.Join(notes, messageSeparator))}, mainPort, nil
}

func (b *aiBundle) nodeDocumentPublish(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "document_id")
	if err != nil {
		return nil, nil, err
	}
	if p["published"] == "false" {
		if err := b.host.UnpublishDocument(ctx, s.access, id); err != nil {
			return nil, nil, err
		}
		return map[string]any{"message": fmt.Sprintf("Page %d unpublished", id)}, mainPort, nil
	}
	if err := b.host.PublishDocument(ctx, s.access, id, nil); err != nil {
		return nil, nil, err
	}
	return map[string]any{"message": fmt.Sprintf("Page %d published", id)}, mainPort, nil
}

func (b *aiBundle) nodeDocumentDelete(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "document_id")
	if err != nil {
		return nil, nil, err
	}
	if err := b.host.DeleteDocument(ctx, s.access, id); err != nil {
		return nil, nil, err
	}
	return map[string]any{"message": fmt.Sprintf("Page %d moved to the trash", id)}, mainPort, nil
}

func (b *aiBundle) nodeDocumentTranslate(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	id, err := requireID(p, "document_id")
	if err != nil {
		return nil, nil, err
	}
	doc, err := b.loadDocument(ctx, s.access, id)
	if err != nil {
		return nil, nil, err
	}
	target := p["target_language"]
	if target == "" {
		if target, err = b.nextLanguage(ctx, doc.Language); err != nil {
			return nil, nil, err
		}
	}
	editables, err := b.loadEditables(ctx, s.access, doc.ID)
	if err != nil {
		return nil, nil, err
	}
	translated, changed, err := b.translateEditables(ctx, editables, doc.Language, target)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"changed": float64(changed), "target_language": target}
	if targetID := parseID(p["target_document_id"]); targetID > 0 {
		converted := make([]bundle.Editable, 0, len(translated))
		for _, e := range translated {
			var data map[string]any
			if err := json.Unmarshal(e.Data, &data); err != nil || data == nil {
				continue
			}
			converted = append(converted, bundle.Editable{Name: e.Name, Type: e.Type, Data: data})
		}
		if err := b.host.SaveDocumentEditables(ctx, s.access, targetID, converted); err != nil {
			return nil, nil, err
		}
		out["message"] = fmt.Sprintf("%d texts translated to %s and saved as draft in page %d", changed, target, targetID)
	} else {
		out["message"] = fmt.Sprintf("%d texts translated to %s (not saved, set a target page)", changed, target)
	}
	return out, mainPort, nil
}
