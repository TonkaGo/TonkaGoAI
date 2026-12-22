package tonkagoai

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// objectEditor is what the object actions need besides bundle.Host.
type objectEditor interface {
	bundle.ObjectStateHost
	bundle.ObjectImportHost
	bundle.ObjectQueryHost
}

func (b *aiBundle) objectEditor() (objectEditor, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	editor, ok := b.host.(objectEditor)
	if !ok {
		return nil, errors.New("the core is too old for object changes, update TonkaGoCore")
	}
	return editor, nil
}

// savedObject returns the saved state of an object, which can be newer
// than the published one: a change must not bring back older values.
func (b *aiBundle) savedObject(ctx context.Context, access bundle.Access, id int64) (*bundle.ObjectState, error) {
	editor, err := b.objectEditor()
	if err != nil {
		return nil, err
	}
	state, err := editor.ObjectState(ctx, access, id)
	if err != nil {
		return nil, fmt.Errorf("load object %d: %w", id, err)
	}
	if state == nil {
		return nil, fmt.Errorf("object %d: %w", id, bundle.ErrNotFound)
	}
	return state, nil
}

// translateSavedObject fills the empty languages of the text fields from
// the default language and saves a draft. Existing texts stay. A variant
// only gets translations for the texts that it stores itself.
func (b *aiBundle) translateSavedObject(ctx context.Context, access bundle.Access, id int64) (*bundle.ObjectState, int, error) {
	state, err := b.savedObject(ctx, access, id)
	if err != nil {
		return nil, 0, err
	}
	editor, err := b.objectEditor()
	if err != nil {
		return nil, 0, err
	}
	fields, err := b.objectFields(ctx, editor, access, state.ClassKey)
	if err != nil {
		return nil, 0, err
	}
	from, err := b.defaultLanguage(ctx)
	if err != nil {
		return nil, 0, err
	}
	languages, err := b.host.Languages(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("load languages: %w", err)
	}
	data, changed := map[string]any{}, 0
	for _, field := range fields {
		if !field.Localized || field.Locked || (field.Type != "input" && field.Type != "textarea" && field.Type != "wysiwyg") {
			continue
		}
		texts, _ := state.Own[field.Name].(map[string]any)
		source, _ := texts[from].(string)
		if strings.TrimSpace(source) == "" {
			continue
		}
		added := map[string]any{}
		for _, language := range languages {
			if present, _ := texts[language.Code].(string); !language.Active || language.Code == from || strings.TrimSpace(present) != "" {
				continue
			}
			payload := map[string]any{"value": source}
			if err := translateFields(payload, field.Type, b.translator(ctx, from, language.Code)); err != nil {
				return nil, 0, err
			}
			added[language.Code] = payload["value"]
			changed++
		}
		if len(added) > 0 {
			data[field.Name] = added
		}
	}
	if changed == 0 {
		return state, 0, nil
	}
	if _, err := editor.ImportObject(ctx, access, bundle.ObjectImport{ClassKey: state.ClassKey, ID: state.ID, Data: data}, false); err != nil {
		return nil, 0, fmt.Errorf("save object: %w", err)
	}
	return state, changed, nil
}

func (b *aiBundle) objectFields(ctx context.Context, editor objectEditor, access bundle.Access, classKey string) ([]bundle.ClassField, error) {
	classes, err := b.host.Classes(ctx)
	if err != nil {
		return nil, fmt.Errorf("load classes: %w", err)
	}
	for _, class := range classes {
		if class.Key != classKey {
			continue
		}
		detail, err := editor.ClassDetail(ctx, access, class.ID)
		if err != nil {
			return nil, fmt.Errorf("load class %s: %w", classKey, err)
		}
		if detail != nil {
			return detail.Fields, nil
		}
	}
	return nil, fmt.Errorf("class %s: %w", classKey, bundle.ErrNotFound)
}
