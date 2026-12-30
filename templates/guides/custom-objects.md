---
page_title: "Custom Objects"
subcategory: ""
description: |-
  How to define custom object types and manage their objects with the NetBox plugin Custom Objects.
---

# Custom Objects

The NetBox plugin [Custom Objects](https://github.com/netboxlabs/netbox-custom-objects) adds object types of your own to NetBox. The provider can define the types and manage their objects.

~> **Experimental.** These resources and data sources may still change in a patch release.

## Requirements

- NetBox 4.5.2 or later, with version 1.0 or later of the plugin (`netboxlabs-netbox-custom-objects`). The tests run with version 1.0.1 on NetBox 4.5, 4.6 and 4.7.
- An API token whose user can view and change custom object types, their fields and constraints, and the objects.

Without the plugin, these resources and data sources report an error. The rest of the provider doesn't need it.

| Resource | Data source | |
|---|---|---|
| `netbox_custom_object_type` | `netbox_custom_object_type` | A type |
| `netbox_custom_object_type_field` | `netbox_custom_object_type_field` | A field of a type |
| `netbox_custom_object_type_constraint` | `netbox_custom_object_type_constraint` | A rule for several fields, such as a unique combination |
| `netbox_custom_object` | `netbox_custom_object`, `netbox_custom_objects` | An object, or all objects that match filters |
| | `netbox_custom_object_links` | The custom objects that refer to a device, site or other object |

## A type and its objects

A type and its objects can be in the same configuration and the same apply:

```terraform
resource "netbox_custom_object_type" "service" {
  name = "service"
  slug = "services"
}

resource "netbox_custom_object_type_field" "service" {
  for_each = {
    name = { type = "text", primary = true, required = true }
    port = { type = "integer" }
    team = { type = "text" }
    host = { type = "object", related_object_type = "dcim.device" }
  }

  custom_object_type  = netbox_custom_object_type.service.id
  name                = each.key
  type                = each.value.type
  primary             = try(each.value.primary, false)
  required            = try(each.value.required, false)
  related_object_type = try(each.value.related_object_type, null)
}

resource "netbox_custom_object" "dns" {
  type = netbox_custom_object_type.service.id
  fields = {
    name = "dns"
    port = 53
  }
  depends_on = [netbox_custom_object_type_field.service]
}
```

Two things matter here:

- **`depends_on` with the fields.** The object only refers to the type, so Terraform doesn't know that it needs the fields. When it creates everything at once, the plan warns that it can't find the fields yet.
- **`type` with the ID.** The slug also works, and is convenient for a type from the NetBox UI. But if the same configuration changes the slug of the type, the plan fails, because the provider can't tell yet that it is still the same type.

If other teams maintain the objects, keep the types in a configuration of their own, and refer to them by slug.

## Fields of an object

`fields` has the fields by name. Values have the form that you would expect:

| Type of the field | Value |
|---|---|
| `text`, `longtext`, `url`, `color`, `mac_address` | `"text"`. A colour is six hexadecimal digits, such as `"00ff00"`. |
| `integer`, `decimal`, `boolean` | `8`, `1.5`, `true` |
| `date`, `datetime` | `"2027-01-31"`, `"2027-01-31T08:00:00Z"` |
| `json` | Any value, such as `{ mtu = 9000 }`. It doesn't need `jsonencode`. |
| `select`, `multiselect` | The value of a choice, or a list of them |
| `object`, `multiobject` | The ID of an object, or a list of IDs |
| `object` or `multiobject` for several types | `{ object_type = "dcim.device", object_id = netbox_device.web.id }`, or a list of these |
| `array` | A list. With `array_tuple_size`, a list of lists. |
| `coordinates` | Two fields: `<name>_latitude` and `<name>_longitude` |

The title of a URL is the field `<name>_title`.

- **Fields that aren't configured are not managed.** Terraform doesn't show or change them. After an import, the state has every field with a value, so that the first plan shows which ones the configuration lacks.
- **Removing a field from `fields` clears it in NetBox.**
- **Another notation of the same value is no change,** for example another time zone, another order of a selection, or `"8"` for `8`.

## References between custom objects

The attribute `object_type` of a type is its name in references. NetBox derives it from an internal number, and it stays the same if the slug changes:

```terraform
resource "netbox_custom_object_type" "cluster" {
  name = "cluster"
  slug = "clusters"
}

resource "netbox_custom_object_type_field" "parent" {
  custom_object_type  = netbox_custom_object_type.cluster.id
  name                = "parent"
  type                = "object"
  related_object_type = netbox_custom_object_type.cluster.object_type
}
```

`custom-objects.<slug>` means the same, for types that Terraform doesn't manage.

## Protection against losing data

NetBox deletes all objects of a type together with the type, and all values of a field together with the field, without asking. The provider checks first:

- Destroying or replacing a type fails if NetBox still has objects of it, whether Terraform manages them or not.
- The same goes for fields of other types that refer to the type, which NetBox deletes too.
- Destroying or replacing a field fails if an object still has a value in it.
- Changing the `type` of a field fails if an object has a value that the change could alter, such as `decimal` to `integer`.

If you want to lose the data, set `force_destroy = true` on the type or field, apply, and then destroy or replace it. The check happens during the apply, so read the plan: it shows when a change replaces a field. These changes do:

- another `type`, unless NetBox can convert the values. It can convert `integer` to `text`, but not `date` to `integer`.
- another `related_object_type`, `related_object_types`, `array_element_type` or `array_tuple_size`
- another `name` of a field with `related_object_types`
- another `config_context_enabled` of a type

For a type that must never go away, also use Terraform's `prevent_destroy`.

### Removing a field

Terraform destroys a field before it updates the objects that depend on it. So remove a field in two steps: first remove it from `fields` of the objects and apply, and then remove the `netbox_custom_object_type_field` and apply again.

## Finding objects

```terraform
data "netbox_custom_objects" "dns" {
  type = "services"

  filter {
    name   = "port"
    values = ["53"]
  }
}

output "hosts" {
  value = { for service in data.netbox_custom_objects.dns.objects : service.id => service.fields.host }
}
```

A text field with the filter logic `loose`, which is the default, matches parts of the text. Add a lookup to be exact: `name__ie` for the whole text in any case, `name__isw` for the start. NetBox ignores a filter that it doesn't know and returns everything, so the provider reports an error for one.

## Importing existing types and objects

```terraform
data "netbox_custom_object_type" "existing" {
  slug = "certificates"
}

output "field_ids" {
  value = { for field in data.netbox_custom_object_type.existing.fields : field.name => field.id }
}
```

Types, fields and constraints are imported by ID, and objects by the ID or slug of the type and their own ID, such as `certificates/12`. `terraform plan -generate-config-out=generated.tf` writes the configuration for `import` blocks.

## Known limits of the plugin

- **Changes of types run one after another.** Version 1.0 of the plugin can fail if a type changes while something else runs. The provider avoids this within one run of Terraform. Don't change types in two runs at the same time.
- **Deleting tags, owners and other objects can fail after a type or field was deleted,** with the error `relation "custom_objects_54" does not exist`. A worker process of NetBox then still has the old type, which can last until NetBox restarts. The provider tries again until another worker process does it. The NetBox UI is affected too.
- **Limits of numbers** (`validation_minimum` and `validation_maximum`) are whole numbers in version 1.0, also for `decimal` fields.
- **`primary`** belongs to one field. Setting it for a second one takes it away from the first.
- NetBox allows 50 types by default (`max_custom_object_types` in the settings of the plugin).
