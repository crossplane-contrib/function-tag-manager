package main

import (
	"slices"

	"github.com/crossplane-contrib/function-tag-manager/filters"
	"github.com/crossplane-contrib/function-tag-manager/input/v1beta1"
	"github.com/crossplane/function-sdk-go/resource"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/fieldpath"
)

// ManagedField returns the fields that hold tags for a resource, and true if
// the resource supports tags.
func ManagedField(desired *resource.DesiredComposed, filter filters.ResourceFilter) (filters.TagFields, bool) {
	if fields, ok := filter[groupKind(desired)]; ok {
		return fields, true
	}

	// Filter out any remaining resources
	return filters.TagFields{}, false
}

// groupKind returns the GroupKind of a resource, as used by filters.
func groupKind(desired *resource.DesiredComposed) string {
	gvk := desired.Resource.GroupVersionKind()

	return gvk.Group + "/" + gvk.Kind
}

// ValidateTags checks the tags the Function would write to a resource against
// the rules of its provider. It applies the real tag changes to a copy of the
// resource, then checks only the tags that are new or have a new value, so tags
// that aren't written, such as those that are retained, overwritten by
// ignoreTags or removed, aren't checked. The limit on the number of tags is
// checked only when the Function increases the number of tags on the resource.
func ValidateTags(desired *resource.DesiredComposed, rules filters.Rules, field string, additional TagUpdater, ignore *TagUpdater, removing []string) error {
	before := currentTags(desired, field)

	updated := &resource.DesiredComposed{Resource: desired.Resource.DeepCopy()}

	// An error here is logged when the tags are applied for real. Validate
	// whatever tags result.
	_ = ApplyTags(updated, field, additional, ignore, removing)

	after := currentTags(updated, field)

	if rules.ValidateTag != nil {
		keys := make([]string, 0, len(after))
		for k := range after {
			keys = append(keys, k)
		}

		slices.Sort(keys)

		for _, k := range keys {
			if v, ok := before[k]; ok && v == after[k] {
				continue
			}

			err := rules.ValidateTag(k, after[k])
			if err != nil {
				return errors.Wrapf(err, "cannot add tag %q", k)
			}
		}
	}

	if rules.MaxTags > 0 && len(after) > rules.MaxTags && len(after) > len(before) {
		return errors.Errorf("the resource would have %d tags, more than the limit of %d", len(after), rules.MaxTags)
	}

	return nil
}

// currentTags returns the tags in a field of a desired composed resource. It
// returns an empty map if the field is missing or null.
func currentTags(desired *resource.DesiredComposed, field string) v1beta1.Tags {
	tags := v1beta1.Tags{}

	_ = fieldpath.Pave(desired.Resource.Object).GetValueInto("spec.forProvider."+field, &tags)
	if tags == nil {
		return v1beta1.Tags{}
	}

	return tags
}
