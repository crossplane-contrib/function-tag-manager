package main

import (
	"dario.cat/mergo"
	"github.com/crossplane-contrib/function-tag-manager/input/v1beta1"
	"github.com/crossplane/function-sdk-go/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/fieldpath"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
)

// IgnoreResourceAnnotation set this annotation to `True` or `true` to disable
// this function from managing the resource's tags.
const IgnoreResourceAnnotation = "tag-manager.fn.crossplane.io/ignore-resource"

// IgnoreResourceLabel supports earlier versions of the function that used
// a label to skip processing of a single resource. Use the annotation instead.
// If both the label and annotation are present, the annotation takes precedence.
const IgnoreResourceLabel = IgnoreResourceAnnotation

// TagUpdater contains tags that are to be updated on a Desired Composed Resource.
type TagUpdater struct {
	// Replace the tag values on the Desired Composed Resource will be overwritten if the keys match.
	Replace v1beta1.Tags
	// Retain the tag values on the Desired Composed Resource if the keys match.
	Retain v1beta1.Tags
}

// getFromFieldPath reads the value at path in the composite resource or the
// environment, depending on t, into out. It returns false if the field doesn't
// exist. That isn't an error, because fromFieldPath often refers to optional
// fields. Any other failure, such as a field that holds the wrong type, is
// returned as an error.
func getFromFieldPath(t v1beta1.TagManagerType, path *string, oxr *resource.Composite, env *unstructured.Unstructured, out any) (bool, error) {
	err := validateFromFieldPath(t, path)
	if err != nil {
		return false, err
	}

	var (
		src    map[string]any
		source string
	)

	switch t {
	case v1beta1.FromCompositeFieldPath:
		source = "composite resource"

		if oxr != nil && oxr.Resource != nil {
			src = oxr.Resource.Object
		}
	case v1beta1.FromEnvironmentFieldPath:
		source = "environment"

		if env != nil {
			src = env.Object
		}
	case v1beta1.FromValue:
		fallthrough
	default:
		return false, errors.Errorf("type %s doesn't read from a field path", t)
	}

	err = fieldpath.Pave(src).GetValueInto(*path, out)
	if fieldpath.IsNotFound(err) {
		return false, nil
	}

	if err != nil {
		return false, errors.Wrapf(err, "cannot read %s field %q", source, *path)
	}

	return true, nil
}

// ResolveAddTags returns tags that will be Retained and Replaced. It also
// returns an error for each fromFieldPath that exists but can't be read as
// tags.
func ResolveAddTags(log logging.Logger, in []v1beta1.AddTag, oxr *resource.Composite, env *unstructured.Unstructured) (TagUpdater, []error) {
	tu := TagUpdater{}

	var errs []error

	for i, at := range in {
		var tags v1beta1.Tags

		switch t := at.GetType(); t {
		case v1beta1.FromValue:
			_ = mergo.Map(&tags, at.Tags)
		case v1beta1.FromCompositeFieldPath, v1beta1.FromEnvironmentFieldPath:
			found, err := getFromFieldPath(t, at.FromFieldPath, oxr, env, &tags)
			if err != nil {
				log.Debug("Unable to read tags from field path", "type", string(t), "error", err)
				errs = append(errs, errors.Wrapf(err, "cannot resolve addTags[%d]", i))

				continue
			}

			if !found {
				log.Debug("Tags field path not found", "type", string(t), "field-path", *at.FromFieldPath)
				continue
			}
		}

		if at.GetPolicy() == v1beta1.ExistingTagPolicyRetain {
			_ = mergo.Map(&tu.Retain, tags)
		} else {
			_ = mergo.Map(&tu.Replace, tags)
		}
	}

	return tu, errs
}

// MergeTags merges tags to a Desired Composed Resource.
// The field is the name of the spec.forProvider field that holds tags.
// It doesn't modify the resource if there are no tags to merge.
func MergeTags(desired *resource.DesiredComposed, tu TagUpdater, field string) error {
	if len(tu.Retain) == 0 && len(tu.Replace) == 0 {
		return nil
	}

	path := "spec.forProvider." + field

	var desiredTags v1beta1.Tags

	// A missing tags field is fine: the merged tags create it. Any other error
	// means the field exists but can't be read as tags. Return it rather than
	// overwrite whatever the field holds.
	err := fieldpath.Pave(desired.Resource.Object).GetValueInto(path, &desiredTags)
	if err != nil && !fieldpath.IsNotFound(err) {
		return errors.Wrapf(err, "cannot get tags from %s", path)
	}

	err = mergo.Map(&desiredTags, tu.Retain)
	if err != nil {
		return err
	}

	err = mergo.Map(&desiredTags, tu.Replace, mergo.WithOverride)
	if err != nil {
		return err
	}

	err = desired.Resource.SetValue(path, desiredTags)

	return err
}

// ResolveIgnoreTags returns tags that are populated from observed resources.
// The observedField is the name of the status.atProvider field that holds the
// tags that exist on the external resource. It isn't necessarily the same as
// the spec.forProvider field: some providers only report tags set outside
// Crossplane in a separate field. It also returns an error for each
// fromFieldPath that exists but can't be read as a list of keys.
func ResolveIgnoreTags(log logging.Logger, in []v1beta1.IgnoreTag, oxr *resource.Composite, observed *resource.ObservedComposed, env *unstructured.Unstructured, observedField string) (*TagUpdater, []error) {
	tu := &TagUpdater{}

	if observed == nil {
		return nil, nil
	}

	var observedTags v1beta1.Tags

	err := fieldpath.Pave(observed.Resource.Object).GetValueInto("status.atProvider."+observedField, &observedTags)
	if err != nil {
		log.Debug("unable to fetch tags from observed resource", "resource", observed.Resource.GetName(), "gvk", observed.Resource.GroupVersionKind().String(), "field", "status.atProvider."+observedField, "error", err)
		return nil, nil
	}

	var errs []error

	for i, at := range in {
		var keys []string

		tags := make(map[string]string)

		switch t := at.GetType(); t {
		case v1beta1.FromValue:
			keys = at.Keys
		case v1beta1.FromCompositeFieldPath, v1beta1.FromEnvironmentFieldPath:
			found, err := getFromFieldPath(t, at.FromFieldPath, oxr, env, &keys)
			if err != nil {
				log.Debug("Unable to read ignore tag keys from field path", "type", string(t), "error", err)
				errs = append(errs, errors.Wrapf(err, "cannot resolve ignoreTags[%d]", i))

				continue
			}

			if !found {
				log.Debug("Ignore tag keys field path not found", "type", string(t), "field-path", *at.FromFieldPath)
				continue
			}
		}

		for _, k := range keys {
			if val, ok := observedTags[k]; ok {
				tags[k] = val
			}
		}

		if at.GetPolicy() == v1beta1.ExistingTagPolicyRetain {
			err := mergo.Map(&tu.Retain, tags)
			if err != nil {
				log.Debug("unable to merge tags from observed resource", "resource", observed.Resource.GetName(), "gvk", observed.Resource.GroupVersionKind().String(), "error", err.Error())
			}
		} else {
			err := mergo.Map(&tu.Replace, tags)
			if err != nil {
				log.Debug("unable to merge tags from observed resource", "resource", observed.Resource.GetName(), "gvk", observed.Resource.GroupVersionKind().String(), "error", err.Error())
			}
		}
	}

	return tu, errs
}

// ResolveRemoveTags resolves the list of tag keys that will be removed. It
// also returns an error for each fromFieldPath that exists but can't be read
// as a list of keys.
func ResolveRemoveTags(log logging.Logger, in []v1beta1.RemoveTag, oxr *resource.Composite, env *unstructured.Unstructured) ([]string, []error) {
	tagKeys := make([]string, 0)

	var errs []error

	for i, at := range in {
		switch t := at.GetType(); t {
		case v1beta1.FromValue:
			tagKeys = append(tagKeys, at.Keys...)
		case v1beta1.FromCompositeFieldPath, v1beta1.FromEnvironmentFieldPath:
			// Read each entry into its own slice, so entries add to the keys
			// rather than overwrite the previous entry's.
			var keys []string

			found, err := getFromFieldPath(t, at.FromFieldPath, oxr, env, &keys)
			if err != nil {
				log.Debug("Unable to read remove tag keys from field path", "type", string(t), "error", err)
				errs = append(errs, errors.Wrapf(err, "cannot resolve removeTags[%d]", i))

				continue
			}

			if !found {
				log.Debug("Remove tag keys field path not found", "type", string(t), "field-path", *at.FromFieldPath)
				continue
			}

			tagKeys = append(tagKeys, keys...)
		}
	}

	return tagKeys, errs
}

// RemoveTags removes tags from a desired composed resource based
// on matching keys. The field is the name of the spec.forProvider field that
// holds tags.
func RemoveTags(desired *resource.DesiredComposed, keys []string, field string) error {
	if len(keys) == 0 {
		return nil
	}

	path := "spec.forProvider." + field

	var desiredTags v1beta1.Tags

	// A missing tags field means there's nothing to remove. Any other error
	// means the field exists but can't be read as tags, so report it.
	err := fieldpath.Pave(desired.Resource.Object).GetValueInto(path, &desiredTags)
	if fieldpath.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return errors.Wrapf(err, "cannot get tags from %s", path)
	}

	numTags := len(desiredTags)
	for _, key := range keys {
		delete(desiredTags, key)
	}

	if numTags > 0 {
		return desired.Resource.SetValue(path, desiredTags)
	}

	return nil
}
