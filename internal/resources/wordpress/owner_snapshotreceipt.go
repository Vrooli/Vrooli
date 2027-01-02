package wordpress

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

type SnapshotReceipt struct {
	SiteID string `json:"siteId"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// InstallDeliveryDestination installs the first-party, local-only MU plugin
// from the caller's pinned repository artifact. Third-party recipe packages
// remain subject to SDA; this method never fetches or installs them.
func (o *Owner) InstallDeliveryDestination(ctx context.Context, siteID, sourcePath, scriptPath string) (DestinationReceipt, error) {
	if err := validateSiteID(siteID); err != nil {
		return DestinationReceipt{}, err
	}
	info, exists, err := o.inspectContainer(ctx, siteContainerPrefix+siteID)
	if err != nil {
		return DestinationReceipt{}, err
	}
	if !exists {
		return DestinationReceipt{}, errors.New("WordPress destination install requires the matching owned site to be running")
	}
	if !ownsContainer(info, siteID, "site") {
		return DestinationReceipt{}, ErrForeignObject
	}
	if info.State.Status != "running" {
		return DestinationReceipt{}, errors.New("WordPress destination install requires the matching owned site to be running")
	}
	fileInfo, err := os.Lstat(sourcePath)
	if err != nil {
		return DestinationReceipt{}, fmt.Errorf("inspect first-party WordPress destination source: %w", err)
	}
	if !fileInfo.Mode().IsRegular() || fileInfo.Size() < 256 || fileInfo.Size() > 128<<10 {
		return DestinationReceipt{}, errors.New("WordPress destination source must be a bounded regular file")
	}
	content, err := os.ReadFile(sourcePath)
	if err != nil {
		return DestinationReceipt{}, err
	}
	if !bytes.Contains(content, []byte("Plugin Name: Vrooli WordPress Delivery Destination")) || !bytes.Contains(content, []byte("vrooli/v1")) {
		return DestinationReceipt{}, errors.New("WordPress destination source does not match the Vrooli local delivery plugin contract")
	}
	scriptInfo, err := os.Lstat(scriptPath)
	if err != nil {
		return DestinationReceipt{}, fmt.Errorf("inspect WordPress form event ID script: %w", err)
	}
	if !scriptInfo.Mode().IsRegular() || scriptInfo.Size() < 64 || scriptInfo.Size() > 32<<10 {
		return DestinationReceipt{}, errors.New("WordPress form event ID source must be a bounded regular file")
	}
	script, err := os.ReadFile(scriptPath)
	if err != nil {
		return DestinationReceipt{}, err
	}
	if !bytes.Contains(script, []byte("vrooli-event-id")) || !bytes.Contains(script, []byte("randomUUID")) {
		return DestinationReceipt{}, errors.New("WordPress form event ID source does not match the first-party script contract")
	}
	container := siteContainerPrefix + siteID
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return DestinationReceipt{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return DestinationReceipt{}, err
	}
	if _, err := o.runner().Run(ctx, "exec", container, "mkdir", "-p", "/var/www/html/wp-content/mu-plugins"); err != nil {
		return DestinationReceipt{}, fmt.Errorf("prepare WordPress MU plugin directory: %w", err)
	}
	if _, err := o.runner().Run(ctx, "cp", sourcePath, container+":/var/www/html/wp-content/mu-plugins/vrooli-delivery-destination.php"); err != nil {
		return DestinationReceipt{}, fmt.Errorf("install first-party WordPress delivery destination: %w", err)
	}
	if _, err := o.runner().Run(ctx, "cp", scriptPath, container+":/var/www/html/wp-content/mu-plugins/vrooli-form-event-id.js"); err != nil {
		return DestinationReceipt{}, fmt.Errorf("install first-party WordPress form event ID script: %w", err)
	}
	if _, err := o.runner().Run(ctx, "exec", container, "php", "-l", "/var/www/html/wp-content/mu-plugins/vrooli-delivery-destination.php"); err != nil {
		return DestinationReceipt{}, fmt.Errorf("validate installed WordPress delivery destination: %w", err)
	}
	if err := o.updateSiteOption(ctx, container, secrets.DatabasePassword, "vrooli_resource_site_id", siteID); err != nil {
		return DestinationReceipt{}, fmt.Errorf("bind first-party delivery destination to the owned WordPress site ID: %w", err)
	}
	url, err := o.siteURL(ctx, container, info)
	if err != nil {
		return DestinationReceipt{}, err
	}
	return DestinationReceipt{SiteID: siteID, Contract: "vrooli.wordpress.delivery.v1", FormEndpoint: url + "/wp-json/vrooli/v1/form-intake", OrderEndpoint: url + "/wp-json/vrooli/v1/shop-order-sync", Status: "installed"}, nil
}

type DestinationReceipt struct {
	SiteID        string `json:"siteId"`
	Contract      string `json:"contract"`
	FormEndpoint  string `json:"formEndpoint"`
	OrderEndpoint string `json:"orderEndpoint"`
	Status        string `json:"status"`
}

// VerifyDeliveryDestination exercises the installed callbacks against the
// live WordPress PHP runtime and MySQL table. It creates only synthetic
// .invalid records and does not create credentials or send network requests.
func (o *Owner) VerifyDeliveryDestination(ctx context.Context, siteID string) (DestinationVerification, error) {
	if err := validateSiteID(siteID); err != nil {
		return DestinationVerification{}, err
	}
	container := siteContainerPrefix + siteID
	info, exists, err := o.inspectContainer(ctx, container)
	if err != nil {
		return DestinationVerification{}, err
	}
	if !exists || !ownsContainer(info, siteID, "site") || info.State.Status != "running" {
		return DestinationVerification{}, errors.New("WordPress destination verification requires the matching owned site to be running")
	}
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return DestinationVerification{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return DestinationVerification{}, err
	}
	formKey, err := randomSecret()
	if err != nil {
		return DestinationVerification{}, err
	}
	orderKey, err := randomSecret()
	if err != nil {
		return DestinationVerification{}, err
	}
	formKey = base64.RawURLEncoding.EncodeToString([]byte(formKey))
	orderKey = base64.RawURLEncoding.EncodeToString([]byte(orderKey))
	code := fmt.Sprintf("$dispatch=static function($method,$payload){$request=new WP_REST_Request('POST','/vrooli/v1/'.$method);$request->set_header('content-type','application/json');$request->set_body(wp_json_encode($payload));$result=$method==='form-intake'?Vrooli_Delivery_Destination::receive_form($request):Vrooli_Delivery_Destination::receive_order($request);if($result instanceof WP_REST_Response){return $result->get_status();}if(is_wp_error($result)){$data=$result->get_error_data();return (int)($data['status']??500);}return 500;};\n$form=['provider'=>'contact-form-7','formId'=>'ground-form','eventId'=>'%s','name'=>'Synthetic Ground','email'=>'ground@example.invalid','message'=>'Synthetic local idempotency check'];\n$order=['siteId'=>'%s','orderId'=>'ground-%s','revision'=>'2026-11-14T12:00:00','status'=>'processing','customerEmail'=>'ground-buyer@example.invalid','items'=>[['productId'=>11,'sku'=>'K3-BOOK-001','quantity'=>1,'total'=>'18.00']]];\n$form1=$dispatch('form-intake',$form);$form2=$dispatch('form-intake',$form);$form['message']='changed payload under same event identity';$formConflict=$dispatch('form-intake',$form);$form['eventId']='bad-email-%s';$form['email']='invalid';$formInvalidEmail=$dispatch('form-intake',$form);$form['eventId']='bad-provider-%s';$form['provider']='elementor-shaped-synthetic';$form['email']='ground@example.invalid';$formInvalidProvider=$dispatch('form-intake',$form);\n$order1=$dispatch('shop-order-sync',$order);$order2=$dispatch('shop-order-sync',$order);$order['revision']='2026-11-14T12:01:00';$order['status']='completed';$orderRevision=$dispatch('shop-order-sync',$order);$order['siteId']='other-site';$orderWrongSite=$dispatch('shop-order-sync',$order);$order['siteId']='%s';$order['orderId']='ground-unknown-%s';$order['revision']='2026-11-14T12:02:00';$order['items'][0]['sku']='K3-UNKNOWN-999';$orderUnknownSku=$dispatch('shop-order-sync',$order);$order['orderId']='ground-missing-revision-%s';unset($order['revision']);$orderMissingRevision=$dispatch('shop-order-sync',$order);\necho wp_json_encode(['form'=>[$form1,$form2,$formConflict],'formRejected'=>[$formInvalidEmail,$formInvalidProvider],'order'=>[$order1,$order2,$orderRevision],'orderRejected'=>[$orderWrongSite,$orderUnknownSku,$orderMissingRevision]]);", formKey, siteID, orderKey, formKey, formKey, siteID, orderKey, orderKey)
	args := o.wpCLIArgs(container, secrets.DatabasePassword, true)
	args = append(args, "wp", "eval", code, "--allow-root")
	output, err := o.runner().Run(ctx, args...)
	if err != nil {
		return DestinationVerification{}, fmt.Errorf("exercise installed WordPress destination callbacks: %w", err)
	}
	var raw struct {
		Form          []int `json:"form"`
		FormRejected  []int `json:"formRejected"`
		Order         []int `json:"order"`
		OrderRejected []int `json:"orderRejected"`
	}
	if err := json.Unmarshal(output, &raw); err != nil || len(raw.Form) != 3 || len(raw.FormRejected) != 2 || len(raw.Order) != 3 || len(raw.OrderRejected) != 3 {
		return DestinationVerification{}, fmt.Errorf("WordPress destination verification returned an invalid receipt: %q", strings.TrimSpace(string(output)))
	}
	receipt := DestinationVerification{SiteID: siteID, Contract: "vrooli.wordpress.delivery.v1", FormStatuses: raw.Form, FormRejectedStatuses: raw.FormRejected, OrderStatuses: raw.Order, OrderRejectedStatuses: raw.OrderRejected, Status: "verified"}
	if raw.Form[0] != 201 || raw.Form[1] != 200 || raw.Form[2] != 409 || raw.FormRejected[0] != 422 || raw.FormRejected[1] != 422 || raw.Order[0] != 201 || raw.Order[1] != 200 || raw.Order[2] != 201 || raw.OrderRejected[0] != 409 || raw.OrderRejected[1] != 422 || raw.OrderRejected[2] != 422 {
		return receipt, errors.New("WordPress destination callback verification failed an idempotency known answer")
	}
	return receipt, nil
}

// VerifyCoreContentGround uses a temporary synthetic WordPress post to check
// custom-field create/read/update behavior in the real local database, then
// deletes that post before returning. It does not claim Pods plugin behavior.
func (o *Owner) VerifyCoreContentGround(ctx context.Context, siteID string) (ContentVerification, error) {
	if err := validateSiteID(siteID); err != nil {
		return ContentVerification{}, err
	}
	container := siteContainerPrefix + siteID
	info, exists, err := o.inspectContainer(ctx, container)
	if err != nil {
		return ContentVerification{}, err
	}
	if !exists || !ownsContainer(info, siteID, "site") || info.State.Status != "running" {
		return ContentVerification{}, errors.New("WordPress content verification requires the matching owned site to be running")
	}
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return ContentVerification{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return ContentVerification{}, err
	}
	code := "$slug='k3-ground-'.strtolower(wp_generate_password(12,false,false));$post_id=0;try{$post_id=wp_insert_post(['post_type'=>'post','post_status'=>'publish','post_title'=>'Synthetic content field ground','post_name'=>$slug],true);if(is_wp_error($post_id)){throw new RuntimeException('post_create_failed');}update_post_meta($post_id,'client_type','synthetic');update_post_meta($post_id,'outcome_metric',24);update_post_meta($post_id,'verified_on','2026-11-14');$initial=['client_type'=>get_post_meta($post_id,'client_type',true),'outcome_metric'=>(int)get_post_meta($post_id,'outcome_metric',true),'verified_on'=>get_post_meta($post_id,'verified_on',true)];$first=update_post_meta($post_id,'outcome_metric',25);$second=update_post_meta($post_id,'outcome_metric',25);$final=(int)get_post_meta($post_id,'outcome_metric',true);$missing=metadata_exists('post',$post_id,'unconfigured_private_field');$keys=get_post_custom_keys($post_id)?:[];$groundKeys=['client_type','outcome_metric','verified_on'];$groundCount=count(array_intersect($keys,$groundKeys));echo wp_json_encode(['exists'=>get_post($post_id)!==null,'fieldCount'=>$groundCount,'initial'=>$initial,'created'=>1,'updated'=>is_int($first)||is_string($first)||$first===true?1:0,'duplicate'=>$second===false&&$final===25?1:0,'finalOutcomeMetric'=>$final,'missingFieldExists'=>$missing]);}finally{if($post_id&&!is_wp_error($post_id)){wp_delete_post($post_id,true);}}"
	args := o.wpCLIArgs(container, secrets.DatabasePassword, true)
	args = append(args, "wp", "eval", code, "--allow-root")
	output, err := o.runner().Run(ctx, args...)
	if err != nil {
		return ContentVerification{}, fmt.Errorf("exercise local WordPress custom-field ground: %w", err)
	}
	var raw struct {
		Exists             bool           `json:"exists"`
		FieldCount         int            `json:"fieldCount"`
		Initial            map[string]any `json:"initial"`
		Created            int            `json:"created"`
		Updated            int            `json:"updated"`
		Duplicate          int            `json:"duplicate"`
		FinalOutcomeMetric int            `json:"finalOutcomeMetric"`
		MissingFieldExists bool           `json:"missingFieldExists"`
	}
	if err := json.Unmarshal(output, &raw); err != nil {
		return ContentVerification{}, fmt.Errorf("decode local WordPress content receipt: %w", err)
	}
	receipt := ContentVerification{SiteID: siteID, FieldCount: raw.FieldCount, Created: raw.Created, Updated: raw.Updated, Duplicate: raw.Duplicate, FinalOutcomeMetric: raw.FinalOutcomeMetric, Status: "verified-and-cleaned"}
	metric, metricOK := raw.Initial["outcome_metric"].(float64)
	if !raw.Exists || !metricOK || metric != 24 || raw.Initial["client_type"] != "synthetic" || raw.Initial["verified_on"] != "2026-11-14" || raw.FieldCount != 3 || raw.Created != 1 || raw.Updated != 1 || raw.Duplicate != 1 || raw.FinalOutcomeMetric != 25 || raw.MissingFieldExists {
		return receipt, fmt.Errorf("local WordPress content ground failed a known answer: %s", strings.TrimSpace(string(output)))
	}
	return receipt, nil
}

type ContentVerification struct {
	SiteID             string `json:"siteId"`
	FieldCount         int    `json:"fieldCount"`
	Created            int    `json:"created"`
	Updated            int    `json:"updated"`
	Duplicate          int    `json:"duplicate"`
	FinalOutcomeMetric int    `json:"finalOutcomeMetric"`
	Status             string `json:"status"`
}

type DestinationVerification struct {
	SiteID                string `json:"siteId"`
	Contract              string `json:"contract"`
	FormStatuses          []int  `json:"formStatuses"`
	FormRejectedStatuses  []int  `json:"formRejectedStatuses"`
	OrderStatuses         []int  `json:"orderStatuses"`
	OrderRejectedStatuses []int  `json:"orderRejectedStatuses"`
	Status                string `json:"status"`
}

// ConfigureFormWebhook enables only the versioned F7 n8n webhook hostname;
// callers cannot direct form submissions to an arbitrary or public URL.
func (o *Owner) ConfigureFormWebhook(ctx context.Context, siteID string, enabled bool) (FormWebhookReceipt, error) {
	if err := validateSiteID(siteID); err != nil {
		return FormWebhookReceipt{}, err
	}
	container := siteContainerPrefix + siteID
	info, exists, err := o.inspectContainer(ctx, container)
	if err != nil {
		return FormWebhookReceipt{}, err
	}
	if !exists || !ownsContainer(info, siteID, "site") || info.State.Status != "running" {
		return FormWebhookReceipt{}, errors.New("form webhook configuration requires the matching owned site to be running")
	}
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return FormWebhookReceipt{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return FormWebhookReceipt{}, err
	}
	target, status := "", "disabled"
	if enabled {
		target, status = "http://n8n:5678/webhook/wordpress-form-intake", "enabled"
	}
	if err := o.updateSiteOption(ctx, container, secrets.DatabasePassword, "vrooli_form_n8n_webhook", target); err != nil {
		return FormWebhookReceipt{}, fmt.Errorf("configure fixed local WordPress-to-n8n form route: %w", err)
	}
	return FormWebhookReceipt{SiteID: siteID, Enabled: enabled, Target: target, Status: status}, nil
}

func (o *Owner) updateSiteOption(ctx context.Context, container, dbPassword, key, value string) error {
	args := o.wpCLIArgs(container, dbPassword, true)
	args = append(args, "wp", "option", "update", key, value, "--autoload=no", "--allow-root")
	if _, err := o.runner().Run(ctx, args...); err == nil {
		return nil
	}
	readArgs := o.wpCLIArgs(container, dbPassword, true)
	readArgs = append(readArgs, "wp", "option", "get", key, "--allow-root")
	current, readErr := o.runner().Run(ctx, readArgs...)
	if readErr == nil && strings.TrimSpace(string(current)) == value {
		return nil
	}
	return fmt.Errorf("WordPress option %q could not be set or verified", key)
}

type FormWebhookReceipt struct {
	SiteID  string `json:"siteId"`
	Enabled bool   `json:"enabled"`
	Target  string `json:"target,omitempty"`
	Status  string `json:"status"`
}

// ApplyRecipe validates that a recipe's exact third-party package set has
// already been staged by SDA before any site change. Actual activation and
// content provisioning are extended below without a raw WP package manager.
func (o *Owner) ApplyRecipe(ctx context.Context, siteID, recipeID, recipePath string) (RecipeReceipt, error) {
	if err := validateSiteID(siteID); err != nil {
		return RecipeReceipt{}, err
	}
	recipe, err := LoadRecipe(recipePath, recipeID)
	if err != nil {
		return RecipeReceipt{}, err
	}
	for _, slug := range recipe.Plugins {
		return RecipeReceipt{}, fmt.Errorf("%w: %s@%s", ErrRecipeMissing, slug, recipe.PackageVersions[slug])
	}
	if recipe.Kind == "content" && recipe.Settings["fieldProvider"] == "wordpress-core-post-meta" {
		return o.applyCoreContentRecipe(ctx, siteID, recipe)
	}
	return RecipeReceipt{SiteID: siteID, RecipeID: recipe.ID, Version: recipe.Version, Status: "ready"}, nil
}

func (o *Owner) applyCoreContentRecipe(ctx context.Context, siteID string, recipe Recipe) (RecipeReceipt, error) {
	container := siteContainerPrefix + siteID
	info, exists, err := o.inspectContainer(ctx, container)
	if err != nil {
		return RecipeReceipt{}, err
	}
	if !exists || !ownsContainer(info, siteID, "site") || info.State.Status != "running" {
		return RecipeReceipt{}, errors.New("core content recipe requires the matching owned site to be running")
	}
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return RecipeReceipt{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return RecipeReceipt{}, err
	}
	posts, ok := recipe.Content["posts"].([]any)
	if !ok || len(posts) == 0 {
		return RecipeReceipt{}, errors.New("core content recipe must include posts")
	}
	for index, raw := range posts {
		post, ok := raw.(map[string]any)
		if !ok {
			return RecipeReceipt{}, fmt.Errorf("core content recipe post %d is not an object", index)
		}
		if err := validateCoreContentPost(post); err != nil {
			return RecipeReceipt{}, fmt.Errorf("core content recipe post %d: %w", index, err)
		}
	}
	payload, err := json.Marshal(posts)
	if err != nil {
		return RecipeReceipt{}, err
	}
	encoded := base64.StdEncoding.EncodeToString(payload)
	code := fmt.Sprintf("$rows=json_decode(base64_decode('%s'),true,512,JSON_THROW_ON_ERROR);$recipe='%s';$created=0;$updated=0;$verified=[];foreach($rows as $row){$content=wp_kses_post($row['content']??'');$excerpt=sanitize_text_field($row['excerpt']??'');$post=get_page_by_path($row['slug'],OBJECT,'post');if($post){$id=(int)$post->ID;if(get_post_meta($id,'_vrooli_recipe_id',true)!==$recipe){throw new RuntimeException('existing_slug_not_owned');}$write=wp_update_post(['ID'=>$id,'post_title'=>$row['title'],'post_content'=>$content,'post_excerpt'=>$excerpt,'post_status'=>$row['status']],true);if(is_wp_error($write)||(int)$write!==$id){throw new RuntimeException('post_update_failed');}$updated++;}else{$id=wp_insert_post(['post_type'=>'post','post_status'=>$row['status'],'post_title'=>$row['title'],'post_content'=>$content,'post_excerpt'=>$excerpt,'post_name'=>$row['slug']],true);if(is_wp_error($id)){throw new RuntimeException('post_create_failed');}$created++;}foreach(['client_type','outcome_metric','verified_on'] as $field){update_post_meta($id,$field,$row[$field]);}$termIds=[];foreach(($row['categories']??[]) as $name){$term=term_exists($name,'category');if(!$term){$term=wp_insert_term($name,'category');}if(is_wp_error($term)){throw new RuntimeException('category_term_failed');}$termIds[]=(int)(is_array($term)?$term['term_id']:$term);} $set=wp_set_post_terms($id,$termIds,'category',false);if(is_wp_error($set)){throw new RuntimeException('category_assign_failed');}$tagIds=[];foreach(($row['tags']??[]) as $name){$term=term_exists($name,'post_tag');if(!$term){$term=wp_insert_term($name,'post_tag');}if(is_wp_error($term)){throw new RuntimeException('tag_term_failed');}$tagIds[]=(int)(is_array($term)?$term['term_id']:$term);} $set=wp_set_post_terms($id,$tagIds,'post_tag',false);if(is_wp_error($set)){throw new RuntimeException('tag_assign_failed');}$actualCats=wp_get_post_terms($id,'category',['fields'=>'names']);$actualTags=wp_get_post_terms($id,'post_tag',['fields'=>'names']);sort($actualCats);sort($actualTags);$wantCats=$row['categories']??[];$wantTags=$row['tags']??[];sort($wantCats);sort($wantTags);$actual=['slug'=>get_post_field('post_name',$id),'title'=>get_post_field('post_title',$id),'content'=>get_post_field('post_content',$id),'excerpt'=>get_post_field('post_excerpt',$id),'status'=>get_post_field('post_status',$id),'client_type'=>get_post_meta($id,'client_type',true),'outcome_metric'=>(int)get_post_meta($id,'outcome_metric',true),'verified_on'=>get_post_meta($id,'verified_on',true),'categories'=>$actualCats,'tags'=>$actualTags];if($actual['slug']!==$row['slug']||$actual['title']!==$row['title']||$actual['content']!==$content||$actual['excerpt']!==$excerpt||$actual['status']!==$row['status']||$actual['client_type']!==$row['client_type']||$actual['outcome_metric']!==(int)$row['outcome_metric']||$actual['verified_on']!==$row['verified_on']||$actualCats!==$wantCats||$actualTags!==$wantTags){throw new RuntimeException('post_field_verify_failed');}update_post_meta($id,'_vrooli_recipe_id',$recipe);$verified[]=$actual;}echo wp_json_encode(['created'=>$created,'updated'=>$updated,'posts'=>$verified]);", encoded, recipe.ID)
	args := o.wpCLIArgs(container, secrets.DatabasePassword, true)
	args = append(args, "wp", "eval", code, "--allow-root")
	output, err := o.runner().Run(ctx, args...)
	if err != nil {
		return RecipeReceipt{}, fmt.Errorf("apply WordPress core content recipe: %w", err)
	}
	var result struct {
		Created int              `json:"created"`
		Updated int              `json:"updated"`
		Posts   []map[string]any `json:"posts"`
	}
	if err := json.Unmarshal(output, &result); err != nil || len(result.Posts) != len(posts) || result.Created+result.Updated != len(posts) {
		return RecipeReceipt{}, fmt.Errorf("WordPress core content recipe returned an invalid receipt: %s", strings.TrimSpace(string(output)))
	}
	return RecipeReceipt{SiteID: siteID, RecipeID: recipe.ID, Version: recipe.Version, Status: "applied-and-verified", PostCount: len(result.Posts), Created: result.Created, Updated: result.Updated}, nil
}

var contentSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func validateCoreContentPost(post map[string]any) error {
	slug, _ := post["slug"].(string)
	title, _ := post["title"].(string)
	content, hasContent := post["content"].(string)
	excerpt, hasExcerpt := post["excerpt"].(string)
	status, _ := post["status"].(string)
	clientType, _ := post["client_type"].(string)
	date, _ := post["verified_on"].(string)
	categories, categoriesOK := contentTermNames(post["categories"])
	tags, tagsOK := contentTermNames(post["tags"])
	metric, ok := post["outcome_metric"].(float64)
	if !contentSlugPattern.MatchString(slug) || strings.TrimSpace(title) == "" || len(title) > 200 || (status != "publish" && status != "draft") || clientType != "synthetic" || !ok || metric < 0 || metric > 1_000_000_000 {
		return errors.New("expected safe slug/title/status and synthetic bounded custom fields")
	}
	if (post["content"] != nil && !hasContent) || (post["excerpt"] != nil && !hasExcerpt) || len(content) > 20_000 || len(excerpt) > 500 || strings.ContainsRune(content, '\x00') || strings.ContainsRune(excerpt, '\x00') {
		return errors.New("content and excerpt must be text within their bounded lengths")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return errors.New("verified_on must be a real YYYY-MM-DD date")
	}
	if !categoriesOK || !tagsOK || len(categories) > 10 || len(tags) > 10 {
		return errors.New("categories and tags must be lists of at most ten safe names")
	}
	return nil
}
