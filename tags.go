package main

import (
	"dario.cat/mergo"
	"github.com/crossplane-contrib/function-tag-manager/input/v1beta1"
	"github.com/crossplane/function-sdk-go/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/fieldpath"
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

// ResolveAddTags returns tags that will be Retained and Replaced.
func (f *Function) ResolveAddTags(in []v1beta1.AddTag, oxr *resource.Composite, env *unstructured.Unstructured) TagUpdater {
	tu := TagUpdater{}

	for _, at := range in {
		var tags v1beta1.Tags

		switch t := at.GetType(); t {
		case v1beta1.FromValue:
			_ = mergo.Map(&tags, at.Tags)
		case v1beta1.FromCompositeFieldPath: // resolve fields
			err := fieldpath.Pave(oxr.Resource.Object).GetValueInto(*at.FromFieldPath, &tags)
			if err != nil {
				f.log.Debug("Unable to read tags from Composite field: ", *at.FromFieldPath, err)
			}
		case v1beta1.FromEnvironmentFieldPath:
			fromMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(env)
			if err != nil {
				f.log.Debug("Unable to convert Environment field to unstructured map: ", *at.FromFieldPath, err)
				continue
			}

			err = fieldpath.Pave(fromMap).GetValueInto(*at.FromFieldPath, &tags)
			if err != nil {
				f.log.Debug("Unable to read tags from Environment field: ", *at.FromFieldPath, err)
				continue
			}
		}

		if at.GetPolicy() == v1beta1.ExistingTagPolicyRetain {
			_ = mergo.Map(&tu.Retain, tags)
		} else {
			_ = mergo.Map(&tu.Replace, tags)
		}
	}

	return tu
}

// MergeTags merges tags to a Desired Composed Resource.
// The field is the name of the spec.forProvider field that holds tags.
func MergeTags(desired *resource.DesiredComposed, tu TagUpdater, field string) error {
	path := "spec.forProvider." + field

	var desiredTags v1beta1.Tags

	_ = fieldpath.Pave(desired.Resource.Object).GetValueInto(path, &desiredTags)

	err := mergo.Map(&desiredTags, tu.Retain)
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
// Crossplane in a separate field.
func (f *Function) ResolveIgnoreTags(in []v1beta1.IgnoreTag, oxr *resource.Composite, observed *resource.ObservedComposed, env *unstructured.Unstructured, observedField string) *TagUpdater {
	tu := &TagUpdater{}

	if observed == nil {
		return nil
	}

	var observedTags v1beta1.Tags

	err := fieldpath.Pave(observed.Resource.Object).GetValueInto("status.atProvider."+observedField, &observedTags)
	if err != nil {
		f.log.Debug("unable to fetch tags from observed resource", "resource", observed.Resource.GetName(), "gvk", observed.Resource.GroupVersionKind().String(), "field", "status.atProvider."+observedField, "error", err)
		return nil
	}

	for _, at := range in {
		var keys []string

		tags := make(map[string]string)

		switch t := at.GetType(); t {
		case v1beta1.FromValue:
			keys = at.Keys
		case v1beta1.FromCompositeFieldPath: // resolve fields
			err := fieldpath.Pave(oxr.Resource.Object).GetValueInto(*at.FromFieldPath, &keys)
			if err != nil {
				f.log.Debug("Unable to read tags from Composite field: ", *at.FromFieldPath, err)
			}
		case v1beta1.FromEnvironmentFieldPath:
			fromMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(env)
			if err != nil {
				f.log.Debug("Unable to convert Environment field to unstructured map: ", *at.FromFieldPath, err)
				continue
			}

			err = fieldpath.Pave(fromMap).GetValueInto(*at.FromFieldPath, &keys)
			if err != nil {
				f.log.Debug("Unable to read tags from Environment field: ", *at.FromFieldPath, err)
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
				f.log.Debug("unable to merge tags from observed resource", observed.Resource.GetName(), observed.Resource.GroupVersionKind().String(), "error", err.Error())
			}
		} else {
			err := mergo.Map(&tu.Replace, tags)
			if err != nil {
				f.log.Debug("unable to merge tags from observed resource", observed.Resource.GetName(), observed.Resource.GroupVersionKind().String(), "error", err.Error())
			}
		}
	}

	return tu
}

// ResolveRemoveTags resolves the list of tag keys that will be removed.
func (f *Function) ResolveRemoveTags(in []v1beta1.RemoveTag, oxr *resource.Composite, env *unstructured.Unstructured) []string {
	tagKeys := make([]string, 0)
	tags := make([]string, 0)

	for _, at := range in {
		switch t := at.GetType(); t {
		case v1beta1.FromValue:
			tagKeys = append(tagKeys, at.Keys...)
		case v1beta1.FromCompositeFieldPath: // resolve fields
			err := fieldpath.Pave(oxr.Resource.Object).GetValueInto(*at.FromFieldPath, &tags)
			if err != nil {
				f.log.Debug("Unable to read tags from Composite field: ", *at.FromFieldPath, err)
			}

		case v1beta1.FromEnvironmentFieldPath:
			fromMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(env)
			if err != nil {
				f.log.Debug("Unable convert Environment field: ", *at.FromFieldPath, err)
			}

			err = fieldpath.Pave(fromMap).GetValueInto(*at.FromFieldPath, &tags)
			if err != nil {
				f.log.Debug("Unable to read tags from Environment field: ", *at.FromFieldPath, err)
			}
		}
	}

	tagKeys = append(tagKeys, tags...)

	return tagKeys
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

	_ = fieldpath.Pave(desired.Resource.Object).GetValueInto(path, &desiredTags)

	numTags := len(desiredTags)
	for _, key := range keys {
		delete(desiredTags, key)
	}

	if numTags > 0 {
		return desired.Resource.SetValue(path, desiredTags)
	}

	return nil
}

// ApplyTags adds, ignores and removes tags on a desired composed resource, in
// that order. It applies every step even if an earlier one fails, and returns
// all the errors.
func ApplyTags(desired *resource.DesiredComposed, field string, additional TagUpdater, ignore *TagUpdater, remove []string) error {
	var errs []error

	err := MergeTags(desired, additional, field)
	if err != nil {
		errs = append(errs, errors.Wrap(err, "cannot add tags"))
	}

	if ignore != nil {
		err := MergeTags(desired, *ignore, field)
		if err != nil {
			errs = append(errs, errors.Wrap(err, "cannot add tags to ignore"))
		}
	}

	err = RemoveTags(desired, remove, field)
	if err != nil {
		errs = append(errs, errors.Wrap(err, "cannot remove tags"))
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}
