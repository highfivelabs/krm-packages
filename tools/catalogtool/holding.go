// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

func init() { commands["holding"] = holdingCmd }

const (
	holdsData = "holds"
	holdsNone = "none"
	kccName   = "google.kcc"
)

// heldKind is one kind of a release and what is said of it.
type heldKind struct {
	provider, group, kind string
	// holds is holdsData or holdsNone; why says what said so.
	holds, why string
	// access says why an object of the kind lets a person or an identity in, or
	// gives a credential; empty for a kind that does neither.
	access string
	// accessField is the first field of spec, in name order, that says who may
	// use the object or sets its password.
	accessField string
}

// The draft, from what a script can read. Whether a kind holds data is judged by
// the first of:
// providers/holding/overrides.txt; a name that says it only configures or links;
// a field or a name that says it holds data; a name that says it only
// configures. A kind that none of them judges holds data: in doubt, it does.
// A kind gives access if an override says so or, with no override, if its name,
// its API group or a field of its spec says so.
var (
	// linkName ends the name of a kind that only ties things together or says how
	// something behaves, whatever its fields: a BackupPolicy has a retention and
	// holds nothing.
	linkName = regexp.MustCompile(`(Association|Attachment|Rule|Rules|Route|Permission|Permissions|Policy|PolicyStatement|` +
		`PolicyAssignment|Member|Membership|Binding|Assignment|Setting|Settings|Alias|Listener|Subscriber|Peering|` +
		`SubnetGroup|Subnet|SecurityGroup|ParameterGroup|OptionGroup|RouteTable|Grant)$`)
	// heldFields are fields, in spec or status, that only something that keeps
	// data has.
	heldFields = regexp.MustCompile(`(?i)^(deletionProtection|deletionProtectionEnabled|finalSnapshot.*|skipFinalSnapshot|` +
		`finalDBSnapshotIdentifier|backupRetention.*|automatedSnapshotRetention.*|snapshotRetention.*|pointInTimeRecovery.*|` +
		`softDeleteRetention.*|allocatedStorage|storageSizeG[Bi]B?|diskSizeG[Bi]B?|volumeSizeInGBs?|sizeInBytes|` +
		`tableSizeBytes|storedBytes|itemCount|objectCount|recordCount|approximateNumberOfMessages|numberOfMessages|` +
		`keyMaterial|privateKey|secretAccessKey)$`)
	// dataName is in the name of a kind that keeps what is put in it.
	dataName = regexp.MustCompile(`(Database|Table|Bucket|Volume|FileSystem|Filesystem|Repository|Snapshot|Backup|Vault|Queue|` +
		`Topic|Stream|Secret|Warehouse|Dataset|Index|LogGroup|Registry|Store|Cache|Disk|Archive|Lake|KeyRing|CryptoKey)s?$`)
	// configName ends the name of a kind that is configuration, unless a field
	// says that it keeps something.
	configName = regexp.MustCompile(`(Configuration|Config|Gateway|Endpoint|Integration|Method|Stage|Webhook|Monitor|Alarm|` +
		`Alert|Notification|Role|Tag|Tags|Mapping|Filter|Schedule|Trigger|Rollout|Target|TargetGroup|Record|RecordSet|` +
		`Address|Network|Interface|Router|Firewall|LoadBalancer|Proxy|Template|Profile|Option|Limit|Quota)$`)

	// accessName ends the name of a kind that lets a person or an identity in,
	// or gives a credential.
	accessName = regexp.MustCompile(`(RoleAssignment|RoleBinding|Role|RolePolicy|PolicyAttachment|PolicyAssignment|IAMMember|` +
		`IAMBinding|IAMPolicy|Permission|Permissions|Grant|Member|Membership|Collaborator|AccessKey|APIKey|ApiKey|Token|` +
		`Credential|Credentials|ServiceAccount|User|Invite|Invitation|AccessControl|AccessEntry|AccessPolicy|Identity|` +
		`Password|SSHKey|SshKey|DeployKey|OAuthClient|OAuthApp|IdentityProvider|FederatedIdentityCredential|Administrator|` +
		`AuthorizationRule|PrincipalAssignment|RoleDefinition|KeyPair|UserPoolClient|HMACKey|HmacKey|LoginProfile|SSLCert|` +
		`ServiceToken|ServicePrincipal|IdentityProviderConfig|TeamRepository|Assignment|Assignments|ShareGroup|GroupMapping|LdapLink|SamlLink|` +
		`RoleTeam|ItemTeam|AuthBackend|SecretId|ApplicationKey|AppKeyRegistration|ServiceAccountSecret|SecretRepository|SecretRepositories|OauthClient|AccessListEntry|SsoSettings|` +
		`SamlConfiguration|GrantOwnership|GrantPrivilegesToShare|RoleGroupTarget|TeamExternalGroup|GroupOwner|SpacesKey|VirtualKey|Share|ShareRecipient|Saml2Integration|SsoConnector|` +
		// A policy that a resource carries, and other ways of letting somebody in.
		`ResourcePolicy|BucketPolicy|TablePolicy|FileSystemPolicy|RegistryPolicy|ClusterPolicy|ChannelPolicy|OriginEndpointPolicy|` +
		`AccessPointPolicy|AuthPolicy|KnowledgeBasePolicy|PartialPolicy|DenyPolicy|AccessBoundaryPolicy|DestinationPolicy|` +
		`RgpPolicy|EgpPolicy|IamPolicy|^RestrictionPolicy|AuthServerPolicy|^PolicyRule|AuthServerPolicyRule|SessionPolicyRule|^Policy|PodIdentityAssociation|` +
		`RoleAssociation|PrincipalAssociation|ResourceAssociation|PermissionAssociation|UserAssociation|EntitlementAssociation|` +
		`PolicyBinding|RoleAttachment|UserToGroupAttachment|PrincipalAttachment|PrincipalPropertyAttachment|AccessPointAttachment|` +
		`CrossAccountAttachment|^Subscriber|EntityAlias|GroupAlias|^GroupRule|FederationRule|TrustRule|IDPConfig|SAMLConfig|` +
		`IdentityPlatformConfig|IdentityPlatformProjectDefaultConfig|AuthBackendConfig|AuthBackendLdapConfig|IdentityMapping|` +
		`IntakeMapping|RoleMapping|WorkspaceMapping|AuthnMapping|ScimIntegration|OauthIntegration|ScimConfig|ScimSettings|` +
		`OrganisationScimSettings|LdapConfiguration|PipelineTrigger|UserProfile|InstanceProfile|` +
		`SingleSignOnConfiguration)s?$`)
	// trustName ends the name of a kind that makes a credential, keeps one, or
	// says whom to trust or how somebody signs in.
	trustName = regexp.MustCompile(`(ServiceAccountKey|APIKeysKey|SshPublicKey|SSHPublicKey|Sshkey|GpgKey|Gpgkey|SshSigningKey|` +
		`PublicKey|PublicKeySet|KeyGroup|Keyset|KeySet|SignedURLKey|CDNKey|SharedKey|SecurityKey|StreamKey|HookKey|SamlKey|` +
		`JsonWebKey|ByokKey|ExternalKey|ResourceServerKey|ClientKey|Certificate|CertificateAuthority|` +
		`CertificateAuthorityActivation|CertificatePool|CertificateOrder|CertificateAssociation|Cert|TrustAnchor|TrustStore|` +
		`TrustStoreRevocation|TrustConfig|TrustProvider|TrustedOrigin|TrustedServer|OpenIDConnectProvider|` +
		`OpenIdConnectProvider|OidcProvider|SAMLProvider|AuthorizationServer|AuthorizationProvider|PermissionSet|` +
		`Authorizer|Authorization|Authentication|Authenticator|AuthorizationPolicy|AuthzPolicy|AuthenticationPolicy|` +
		`AuthConfig|AuthSettings|AuthSettingsV2|BasicAuth|Factor|Entitlement|EntitlementBundle|Secret|SecretVersion|` +
		`SecretSync|CredentialSet|CredentialProvider|CertificateProvider|Access|^Team|^UserGroup|^IamGroup)s?$`)
	// trustPrefix is in the name of a family of kinds that are all about who
	// gets in: Cloudflare Access, and the secret engines and sign-in of Vault.
	trustPrefix = regexp.MustCompile(`^(ZeroTrustAccess|VerifiedAccess|IdentityMfa|Mfa|Kmip|PkiSecretBackend|PkiExternalCa|` +
		`SecretsSync)|SecretBackend|AuthBackend`)
	// accessGroup starts an API group of an identity service: every kind in one
	// gives access unless an override says that it does not.
	accessGroup = regexp.MustCompile(`^(apikeys|auth|authenticator|cognito[a-z]*|factor|federation|iam|identity|` +
		`identityplatform|identitystore|idp|mfa|oidc|pki|rbac|rolesanywhere|scim|sso|verifiedpermissions)\.`)
	// accessField are fields at the top of a spec that say who may use the
	// object, or set the password that lets somebody in.
	accessField = regexp.MustCompile(`^(policy|resourcePolicy|keyPolicy|policyDocument|accessPolicy|accessPolicies|` +
		`accessControl|acl|allowedPrincipals|principal|principals|permissions|masterUserPassword|` +
		`administratorLoginPassword|adminPassword)$`)
	// twinPart is what tells apart the names of two kinds that are the same
	// thing: where it lives, or which version of it it is.
	twinPart = regexp.MustCompile(`(?:Regional|Region|Global|Zonal)([A-Z]|$)|V[0-9]+$`)
)

func holdingCmd(args []string) error {
	if len(args) != 3 || args[2] != "write" && args[2] != "check" {
		return errors.New("usage: catalogtool holding ROOT CRDS write|check")
	}
	root, crds := args[0], args[1]
	overrides, err := readOverrides(filepath.Join(root, "providers", "holding", "overrides.txt"))
	if err != nil {
		return err
	}
	kcc, err := statefulFacts(filepath.Join(root, "providers", kccName, "facts.yaml"))
	if err != nil {
		return err
	}
	kinds, err := releasedKinds(filepath.Join(root, "providers", "holding", "releases.txt"), crds)
	if err != nil {
		return err
	}
	if err := judge(kinds, overrides, kcc); err != nil {
		return err
	}
	return writeHolding(root, kinds, args[2] == "check")
}

// override is a hand judgment: what is said of a kind of a provider.
type override struct {
	// group is a pattern for the API group, as path.Match reads it; empty when
	// the line names none.
	provider, group, kind, says, why string
	used                             bool
}

// readOverrides reads lines of `provider kind holds|none|access|noaccess why`.
// A kind is written `Kind` or `group/Kind`; the provider and the group may be
// patterns, as path.Match reads them.
func readOverrides(file string) ([]*override, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []*override
	for s, n := bufio.NewScanner(f), 1; s.Scan(); n++ {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.SplitN(line, " ", 4)
		if len(p) != 4 || !slices.Contains([]string{holdsData, holdsNone, "access", "noaccess"}, p[2]) {
			return nil, fmt.Errorf("%s:%d: want `provider kind holds|none|access|noaccess why`", file, n)
		}
		for _, kind := range strings.Split(p[1], ",") {
			o := &override{provider: p[0], kind: kind, says: p[2], why: p[3]}
			if group, name, ok := strings.Cut(kind, "/"); ok {
				o.group, o.kind = group, name
			}
			out = append(out, o)
		}
	}
	return out, nil
}

// statefulFacts are the kinds that Config Connector's hand-written facts say
// hold data.
func statefulFacts(file string) (map[string]bool, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var facts struct {
		Provider struct {
			Spec struct {
				Cloud struct {
					Stateful []string `json:"stateful"`
				} `json:"cloud"`
			} `json:"spec"`
		} `json:"provider"`
	}
	if err := yaml.Unmarshal(b, &facts); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	out := map[string]bool{}
	for _, k := range facts.Provider.Spec.Cloud.Stateful {
		out[k] = true
	}
	return out, nil
}

type crdDoc struct {
	Kind string `json:"kind"`
	Spec struct {
		Group string `json:"group"`
		Names struct {
			Kind string `json:"kind"`
		} `json:"names"`
		Versions []struct {
			Schema struct {
				OpenAPIV3Schema schemaNode `json:"openAPIV3Schema"`
			} `json:"schema"`
		} `json:"versions"`
	} `json:"spec"`
}

type schemaNode struct {
	Properties map[string]*schemaNode `json:"properties"`
	Items      *schemaNode            `json:"items"`
}

// heldField is the first field, in name order, that says data is kept.
func heldField(n *schemaNode, at string) string {
	if n == nil {
		return ""
	}
	for _, name := range slices.Sorted(maps.Keys(n.Properties)) {
		p := name
		if at != "" {
			p = at + "." + name
		}
		// A reference names another object: its fields say nothing of this one.
		if strings.HasSuffix(name, "Ref") || strings.HasSuffix(name, "Refs") {
			continue
		}
		if heldFields.MatchString(name) {
			return p
		}
		if found := heldField(n.Properties[name], p); found != "" {
			return found
		}
	}
	return heldField(n.Items, at+"[]")
}

// releasedKinds are the kinds of every release the file names, each with its
// draft: the field that says it keeps data, if any.
func releasedKinds(releases, crds string) ([]*heldKind, error) {
	b, err := os.ReadFile(releases)
	if err != nil {
		return nil, err
	}
	seen := map[string]*heldKind{}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 4 {
			return nil, fmt.Errorf("%s: want `provider repository ref commit`: %s", releases, line)
		}
		dir := filepath.Join(crds, f[0], path.Base(f[1])+"@"+strings.TrimPrefix(f[3], "-")+f[2])
		files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(filepath.Join(dir, ".done")); err != nil {
			return nil, fmt.Errorf("%s %s: its CRDs were not fetched", f[1], f[2])
		}
		for _, file := range files {
			if err := readKinds(file, f[0], seen); err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
		}
	}
	out := slices.Collect(maps.Values(seen))
	slices.SortFunc(out, func(a, b *heldKind) int {
		return strings.Compare(a.provider+" "+a.group+"/"+a.kind, b.provider+" "+b.group+"/"+b.kind)
	})
	return out, nil
}

// docBreak separates the documents of a YAML stream.
var docBreak = regexp.MustCompile(`(?m)^---[ \t]*$`)

func readKinds(file, provider string, seen map[string]*heldKind) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	for _, doc := range docBreak.Split(string(raw), -1) {
		if !strings.Contains(doc, "CustomResourceDefinition") {
			continue
		}
		var c crdDoc
		if err := yaml.Unmarshal([]byte(doc), &c); err != nil {
			return err
		}
		if c.Kind != "CustomResourceDefinition" {
			continue
		}
		key := provider + " " + c.Spec.Group + "/" + c.Spec.Names.Kind
		k := seen[key]
		if k == nil {
			k = &heldKind{provider: provider, group: c.Spec.Group, kind: c.Spec.Names.Kind}
			seen[key] = k
		}
		for _, v := range c.Spec.Versions {
			top := v.Schema.OpenAPIV3Schema.Properties
			if spec := top["spec"]; spec != nil {
				for _, name := range slices.Sorted(maps.Keys(spec.Properties)) {
					if accessField.MatchString(name) && k.accessField == "" {
						k.accessField = "spec." + name
					}
				}
			}
			for _, part := range []string{"spec", "status"} {
				if f := heldField(top[part], part); f != "" && k.why == "" {
					k.why = f
				}
			}
		}
	}
	return nil
}

// judge says of each kind whether it holds data and whether it gives access.
func judge(kinds []*heldKind, overrides []*override, kcc map[string]bool) error {
	// wide are the groups that a line naming no group was applied to.
	wide := map[*override]map[string][]string{}
	said := func(k *heldKind, values ...string) *override {
		for _, o := range overrides {
			if ok, _ := path.Match(o.provider, k.provider); ok && o.kind == k.kind && slices.Contains(values, o.says) {
				if o.group == "" {
					if wide[o] == nil {
						wide[o] = map[string][]string{}
					}
					if !slices.Contains(wide[o][k.provider], k.group) {
						wide[o][k.provider] = append(wide[o][k.provider], k.group)
					}
				} else if ok, _ := path.Match(o.group, k.group); !ok {
					continue
				}
				o.used = true
				return o
			}
		}
		return nil
	}
	var unsaid []string
	for _, k := range kinds {
		field := k.why
		switch o := said(k, holdsData, holdsNone); {
		case o != nil:
			k.holds, k.why = o.says, "judged: "+o.why
		case k.provider == kccName && kcc[k.kind]:
			k.holds, k.why = holdsData, "providers/google.kcc/facts.yaml"
		case linkName.MatchString(k.kind):
			k.holds, k.why = holdsNone, "its name: it only links or configures"
		case field != "":
			k.holds, k.why = holdsData, "field "+field
		case dataName.MatchString(k.kind):
			k.holds, k.why = holdsData, "its name: it keeps what is put in it"
		case configName.MatchString(k.kind):
			k.holds, k.why = holdsNone, "its name: configuration"
		default:
			k.holds, k.why = holdsData, "open: nothing says that it holds none"
		}
		// Config Connector's descriptor is written by hand, so a kind that the
		// draft says holds data has to be named there, or judged to hold none.
		if k.provider == kccName && k.holds == holdsData && !kcc[k.kind] {
			unsaid = append(unsaid, fmt.Sprintf("%s (%s)", k.kind, k.why))
		}
		switch o := said(k, "access", "noaccess"); {
		case o == nil && strings.HasPrefix(k.why, "judged: access:"):
			k.access = strings.TrimPrefix(k.why, "judged: access: ")
		case o == nil && (accessName.MatchString(k.kind) || trustName.MatchString(k.kind) || trustPrefix.MatchString(k.kind)):
			k.access = "its name"
		case o == nil && accessGroup.MatchString(k.group):
			k.access = "its API group: an identity service"
		case o == nil && k.accessField != "":
			k.access = "field " + k.accessField
		case o != nil && o.says == "access":
			k.access = o.why
		}
	}
	for _, o := range overrides {
		if !o.used {
			return fmt.Errorf("overrides.txt: no release has %s %s (%s)", o.provider, o.name(), o.says)
		}
		for _, provider := range slices.Sorted(maps.Keys(wide[o])) {
			if groups := wide[o][provider]; len(groups) > 1 {
				return fmt.Errorf("overrides.txt: %s %s (%s) names a kind of several groups (%s): "+
					"write group/Kind, or */Kind if it is meant for all", o.provider, o.kind, o.says, strings.Join(groups, ", "))
			}
		}
	}
	if err := twinsAgree(kinds); err != nil {
		return err
	}
	if unsaid != nil {
		return fmt.Errorf("say whether these Config Connector kinds hold data, in providers/google.kcc/facts.yaml "+
			"(stateful) or providers/holding/overrides.txt (none):\n  %s", strings.Join(unsaid, "\n  "))
	}
	return nil
}

// name is the kind as its line writes it.
func (o *override) name() string {
	if o.group == "" {
		return o.kind
	}
	return o.group + "/" + o.kind
}

// families are the providers that make the same cloud's things.
var families = map[string]string{
	kccName: "google", "hfl.config-connector-extensions": "google",
	"aws.ack": "aws", "hfl.ack-extensions": "aws",
	"azure.aso": "azure", "hfl.aso-extensions": "azure",
}

// twinsAgree fails when a kind is judged to hold nothing and its twin to hold
// data: the same name in the same service of one cloud, zonal, regional or
// global, of one version or another. A line in overrides.txt that says why it
// holds nothing lets them differ.
func twinsAgree(kinds []*heldKind) error {
	twin := func(k *heldKind) string {
		family := families[k.provider]
		if family == "" {
			family = k.provider
		}
		service, _, _ := strings.Cut(k.group, ".")
		return family + " " + service + " " + twinPart.ReplaceAllString(k.kind, "$1")
	}
	holding := map[string]*heldKind{}
	for _, k := range kinds {
		if key := twin(k); k.holds == holdsData && holding[key] == nil {
			holding[key] = k
		}
	}
	var differ []string
	for _, k := range kinds {
		if h := holding[twin(k)]; h != nil && k.holds == holdsNone && !strings.HasPrefix(k.why, "judged: ") {
			differ = append(differ, fmt.Sprintf("%s %s/%s holds nothing (%s), %s %s/%s holds data (%s)",
				k.provider, k.group, k.kind, k.why, h.provider, h.group, h.kind, h.why))
		}
	}
	if differ != nil {
		return fmt.Errorf("these twins disagree; judge them alike, or say in providers/holding/overrides.txt "+
			"why one holds nothing:\n  %s", strings.Join(differ, "\n  "))
	}
	return nil
}

// writtenProvider is a descriptor that is written from the judgments alone.
type writtenProvider struct{ name, display, about, group, deletion string }

func writtenProviders(names []string) []writtenProvider {
	var out []writtenProvider
	for _, name := range names {
		switch name {
		case kccName:
		case "aws.ack":
			out = append(out, writtenProvider{name, "AWS Controllers for Kubernetes", "AWS resources as Kubernetes objects.", "*.services.k8s.aws",
				"annotation: services.k8s.aws/deletion-policy\n        keep: retain\n        delete: delete"})
		case "azure.aso":
			out = append(out, writtenProvider{name, "Azure Service Operator", "Azure resources as Kubernetes objects.", "*.azure.com",
				"annotation: serviceoperator.azure.com/reconcile-policy\n        keep: detach-on-delete\n        delete: manage"})
		default:
			repo := strings.TrimPrefix(name, "hfl.")
			short := map[string]string{"ack-extensions": "aws", "aso-extensions": "azure", "config-connector-extensions": "gcp"}[repo]
			if short == "" {
				short = strings.TrimSuffix(repo, "-krm-extensions")
			}
			out = append(out, writtenProvider{name, repo, "The kinds of " + repo + ".", "*." + short + ".hfl.dev", ""})
		}
	}
	return out
}

func writeHolding(root string, kinds []*heldKind, check bool) error {
	files := map[string][]byte{}
	var ledger, data, access bytes.Buffer
	ledger.WriteString("# Written by `task holding`: every kind of the releases in releases.txt, whether\n" +
		"# it holds data and why, and whether it gives access.\n")
	groups := map[string][]string{}
	stateful := map[string]map[string]bool{}
	for _, k := range kinds {
		fmt.Fprintf(&ledger, "%s %s/%s %s: %s", k.provider, k.group, k.kind, k.holds, k.why)
		if k.access != "" {
			fmt.Fprintf(&ledger, "; access: %s", k.access)
			fmt.Fprintf(&access, "%s/%s\n", k.group, k.kind)
		}
		ledger.WriteByte('\n')
		if stateful[k.provider] == nil {
			stateful[k.provider] = map[string]bool{}
		}
		if k.holds == holdsData {
			stateful[k.provider][k.kind] = true
		}
	}
	// A descriptor names kinds without their group, so a name that holds data
	// in one of a provider's groups holds it in all: Bundt's copy says the same.
	for _, k := range kinds {
		// ACK's own objects, which its descriptor's groups leave out, make
		// nothing in the cloud.
		if k.group == "services.k8s.aws" {
			continue
		}
		name := k.kind
		if stateful[k.provider][name] {
			name += "*"
		}
		groups[k.group] = append(groups[k.group], name)
	}
	data.WriteString("# Written by `task holding` in highfivelabs/krm-packages; don't edit.\n" +
		"# Every kind of the releases it judges, by API group: `*` marks one that holds data.\n")
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		names := groups[group]
		slices.Sort(names)
		fmt.Fprintf(&data, "%s %s\n", group, strings.Join(slices.Compact(names), " "))
	}
	files["providers/holding/kinds.txt"] = ledger.Bytes()
	files["providers/holding/bundt/holding.txt"] = data.Bytes()
	files["providers/holding/bundt/access.txt"] = append([]byte("# Written by `task holding` in highfivelabs/krm-packages; don't edit.\n"+
		"# The kinds whose objects let a person or an identity in, or give a credential.\n"), access.Bytes()...)
	for _, p := range writtenProviders(slices.Sorted(maps.Keys(stateful))) {
		var b bytes.Buffer
		fmt.Fprintf(&b, "# Written by `task holding` from providers/holding; don't edit.\n"+
			"apiVersion: bundt.hfl.dev/v1beta1\nkind: Provider\nmetadata:\n  name: %s\n  displayName: %s\n  description: %s\n"+
			"spec:\n  version: \"0.1.0\"\n  cloud:\n    groups: [\"%s\"]\n", p.name, p.display, p.about, p.group)
		if p.deletion != "" {
			fmt.Fprintf(&b, "    deletion:\n        %s\n", p.deletion)
		}
		b.WriteString("    # Deleting one of these loses what a person or an app put in it, or may.\n    stateful:\n")
		for _, kind := range slices.Sorted(maps.Keys(stateful[p.name])) {
			fmt.Fprintf(&b, "      - %s\n", kind)
		}
		files["providers/"+p.name+"/provider.yaml"] = b.Bytes()
	}
	var stale []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file := filepath.Join(root, name)
		if check {
			if have, err := os.ReadFile(file); err != nil || !bytes.Equal(have, files[name]) {
				stale = append(stale, name)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, files[name], 0o644); err != nil {
			return err
		}
	}
	if stale != nil {
		return fmt.Errorf("not what the releases and the judgments give; run `task holding`:\n  %s", strings.Join(stale, "\n  "))
	}
	return nil
}
