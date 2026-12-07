# A fleet of one root module

Five states of one root module, `app-stack`, for `offramp compose` in fleet
mode (`fleet_test.go`, `docs/compose.md`, "Fleet mode"). `gen.py` writes
the raw states from `google-provider-schema.json`, so every attribute the
provider declares is present, as an apply leaves it; the tools themselves
write the `show -json` forms.

| File | Instance | Written by | How |
| --- | --- | --- | --- |
| `alpha.tfstate` | alpha, `us-east4`, prod | Terraform (raw, format 4) | `gen.py` |
| `bravo.tfstate` | bravo, `us-central1`, prod | OpenTofu (raw: providers on `registry.opentofu.org`) | `gen.py` |
| `charlie.terraform-1.5.4.show.json` | charlie, `europe-west1`, staging | Terraform 1.5.4 | `terraform show -json` of `gen.py`'s `charlie.tfstate` |
| `delta.opentofu-1.13.11.show.json` | delta, `us-east1`, staging | OpenTofu 1.13.11 | `tofu show -json` of `gen.py`'s `delta.tfstate` |
| `echo.tfstate` | echo, `asia-southeast1`, prod, module ref v1.3.0 | Terraform (raw) | `gen.py` |
| `fleet.yaml` | | | the fleet manifest: each state with the module's source and ref |
| `google-provider-schema.json` | | Terraform 1.5.4 | `terraform providers schema -json` for `hashicorp/google` 8.12.0, cut to the six resource types used, descriptions removed |

What the instances set differently, and so what the composed interface
must be, is listed at the top of `fleet_test.go`.

To regenerate, initialize a directory with `hashicorp/google` 8.12.0 for
each tool and run:

```sh
TF=<terraform dir> TOFU=<tofu dir> ./regen.sh
```
