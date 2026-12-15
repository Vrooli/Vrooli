// AUTO-GENERATED — do not edit by hand.
//
// Source : api/internal/capability/manifests.seed.json
// Codegen: api/cmd/gen-capability (invoked by `make capability-gen`)
// Drift  : api/internal/capability/render_test.go fails the build if this file is stale.
//
// Data only: the submit command builder and flag definitions live in register.go.

package ai

var generatedSubmitSpecs = []submitSpec{
	{Verb: "generate", Op: "text_to_image", Desc: "Generate an image from a text prompt", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan"}},
	{Verb: "img2img", Op: "image_to_image", Desc: "Transform an input image guided by a prompt", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan", "strength"}},
	{Verb: "edit", Op: "edit_instruct", Desc: "Edit an image from a natural-language instruction (identity-preserving)", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan", "strength"}},
	{Verb: "inpaint", Op: "inpaint", Desc: "Regenerate a masked region from a prompt", NeedsInput: true, NeedsMask: true, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan", "mask", "crop-to-mask", "crop-context-pixels", "crop-max-edge-px", "neutralize-masked-pixels"}},
	{Verb: "outpaint", Op: "outpaint", Desc: "Expand an image beyond its borders, generating the new region from a prompt", NeedsInput: true, NeedsMask: true, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan", "mask"}},
	{Verb: "object-removal", Op: "object_removal", Desc: "Remove a masked object and fill the gap", NeedsInput: true, NeedsMask: true, NeedsReference: false, Flags: []string{"mask", "mask-expansion", "remove-region"}},
	{Verb: "bg-removal", Op: "background_removal", Desc: "Remove the background to transparency", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "background-replace", Op: "background_replace", Desc: "Replace the background behind a masked subject from a prompt", NeedsInput: true, NeedsMask: true, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan", "mask"}},
	{Verb: "face-swap", Op: "face_swap", Desc: "Put the face from a reference image onto a target image (SFW only; local models, with a consent affirmation for non-local routes)", NeedsInput: true, NeedsMask: false, NeedsReference: true, Flags: []string{"reference", "target-face", "source-face", "all-faces", "color-match", "no-occlusion", "extent", "match", "skin-target", "face-strength", "prompt", "seed", "auto-scan"}},
	{Verb: "garment-replace", Op: "garment_replace", Desc: "Replace or restyle clothing, hair, or makeup on a masked region from a prompt", NeedsInput: true, NeedsMask: true, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg-scale", "variations", "auto-scan", "mask"}},
	{Verb: "color-transfer", Op: "color_transfer", Desc: "Recolour a masked region of an image to match the colour of a reference (skin tone, hair colour), keeping its own shading and texture", NeedsInput: true, NeedsMask: true, NeedsReference: true, Flags: []string{"mask", "reference", "strength", "luminance", "flatten", "feather-px"}},
	{Verb: "pose-chart", Op: "pose_chart_split", Desc: "Find the poses on a pose chart (a sheet of figures in a grid or any other arrangement) and return each pose's cell", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"grid", "gap", "padding"}},
	{Verb: "pose", Op: "pose_extract", Desc: "Read the pose of the people in an image as body and hand keypoints (photos and line-art figures)", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"box", "max-people", "prepare"}},
	{Verb: "pose-generate", Op: "pose_generate", Desc: "Put a character, written or shown in a reference picture, in the pose of a photo, a line-art figure or one cell of a pose chart", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "steps", "cfg-scale", "variations", "auto-scan", "reference", "pose-cell", "pose-grid", "pose-prepare", "pose-strength", "character-strength"}},
	{Verb: "mask-composite", Op: "mask_composite", Desc: "Lay a second image into the first through a mask, with a grown, feathered seam (the changed hair of an edited photo onto the original)", NeedsInput: true, NeedsMask: true, NeedsReference: true, Flags: []string{"mask", "reference", "grow-px", "feather-px"}},
	{Verb: "upscale", Op: "upscale", Desc: "Super-resolve / enlarge an image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"scale"}},
	{Verb: "denoise", Op: "denoise", Desc: "Reduce noise / deblur an image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "deblur", Op: "deblur", Desc: "Sharpen and remove motion/defocus blur from an image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "naturalize", Op: "naturalize", Desc: "Reintroduce realistic texture/grain to over-smoothed (restored/upscaled) images", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"realism", "face-aware"}},
	{Verb: "colorize", Op: "colorize", Desc: "Add realistic colour to a grayscale / black-and-white image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "old-photo-restore", Op: "old_photo_restore", Desc: "Repair scratches, fading, and damage on old photographs", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "face-restore", Op: "face_restore", Desc: "Restore degraded faces in a photo", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "segment", Op: "segment", Desc: "Segment objects/regions in an image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"selection", "text"}},
	{Verb: "depth", Op: "depth_map", Desc: "Estimate a per-pixel depth map from a single image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "geometry", Op: "scene_geometry", Desc: "Estimate a camera-calibrated floating-point scene geometry bundle", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"support-roi"}},
	{Verb: "image-to-object", Op: "image_to_object", Desc: "Reconstruct a textured 3D prop mesh from one image and optional foreground mask", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"mask", "mesh-resolution"}},
	{Verb: "normal-map", Op: "normal_map", Desc: "Convert image luminance/depth into a tangent-space normal map", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "caption", Op: "caption", Desc: "Describe an image in natural language", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt"}},
	{Verb: "detect", Op: "object_detection", Desc: "Detect and locate objects with bounding boxes", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "tag", Op: "tagging", Desc: "Predict descriptive tags/labels for an image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "embed", Op: "embedding", Desc: "Compute a vector embedding of an image", NeedsInput: true, NeedsMask: false, NeedsReference: false, Flags: []string{}},
	{Verb: "book-art-line-art", Op: "book_art_line_art", Desc: "Book-art preset: line art", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
	{Verb: "book-art-picture-book", Op: "book_art_picture_book", Desc: "Book-art preset: picture book", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
	{Verb: "book-art-comic-ink", Op: "book_art_comic_ink", Desc: "Book-art preset: comic ink", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
	{Verb: "book-art-cookbook", Op: "book_art_cookbook", Desc: "Book-art preset: cookbook", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
	{Verb: "book-art-cover-art", Op: "book_art_cover_art", Desc: "Book-art preset: cover art", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
	{Verb: "book-art-cover", Op: "book_art_cover", Desc: "Book-art preset: styled cover art (auto model)", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
	{Verb: "book-art-illustration", Op: "book_art_illustration", Desc: "Book-art preset: styled interior illustration (auto model)", NeedsInput: false, NeedsMask: false, NeedsReference: false, Flags: []string{"prompt", "negative", "seed", "width", "height", "steps", "width-in", "height-in"}},
}
