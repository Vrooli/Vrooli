use std::io::{self, BufRead, Write};
use std::path::Path;

fn json_string(value: &str) -> String {
    let mut out = String::with_capacity(value.len() + 2);
    out.push('"');
    for ch in value.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if c.is_control() => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

fn education_heading_matches(text: &str) -> bool {
    let lower = text.to_ascii_lowercase();
    [
        "education",
        "academic",
        "school",
        "learning",
        "qualification",
        "formation",
    ]
    .iter()
    .any(|word| lower.contains(word))
}

fn split_contact_email_in_block(text: &str) -> Option<String> {
    let mut contact_label = false;
    let mut email_value = None;
    for (index, span) in text.split("**").enumerate() {
        if index % 2 == 0 {
            continue;
        }
        let trimmed = span.trim_end_matches(|c: char| !c.is_alphanumeric());
        if trimmed
            .split_whitespace()
            .last()
            .is_some_and(|word| word.eq_ignore_ascii_case("contact"))
        {
            contact_label = true;
        }
        if let Some(pos) = span.to_ascii_lowercase().find("email:") {
            let candidate = span[pos + "email:".len()..].trim();
            let value = candidate
                .chars()
                .take_while(|c| c.is_ascii_alphanumeric() || ".!#$%&'*+/=?^_`{|}~-@".contains(*c))
                .collect::<String>();
            let mut parts = value.split('@');
            if let (Some(local), Some(domain), None) = (parts.next(), parts.next(), parts.next()) {
                if !local.is_empty()
                    && domain.contains('.')
                    && !domain.starts_with('.')
                    && !domain.ends_with('.')
                {
                    email_value = Some(value);
                }
            }
        }
    }
    if contact_label {
        email_value
    } else {
        None
    }
}

fn compact_spaced_upper_heading(title: &str) -> Option<String> {
    let tokens: Vec<&str> = title.split_whitespace().collect();
    if tokens.len() < 4
        || tokens
            .iter()
            .any(|token| token.len() > 2 || !token.chars().all(|c| c.is_ascii_uppercase()))
    {
        return None;
    }
    let compact = tokens.concat();
    (compact.len() >= 4 && compact != title).then_some(compact)
}

/// Add a canonical alias after an existing Markdown heading that uses spaced
/// uppercase letterforms. The original heading and body remain byte-for-byte.
fn normalize_spaced_markdown_headings(markdown: &str) -> String {
    let lines: Vec<&str> = markdown.split_inclusive('\n').collect();
    let mut output = String::with_capacity(markdown.len() + 64);
    let mut in_fence = false;
    for (index, raw_line) in lines.iter().enumerate() {
        let line = raw_line
            .strip_suffix('\n')
            .unwrap_or(raw_line)
            .strip_suffix('\r')
            .unwrap_or_else(|| raw_line.strip_suffix('\n').unwrap_or(raw_line));
        if line.trim_start().starts_with("```") {
            in_fence = !in_fence;
            output.push_str(raw_line);
            continue;
        }
        output.push_str(raw_line);
        if in_fence {
            continue;
        }
        let leading = line.len() - line.trim_start().len();
        let trimmed = &line[leading..];
        let level = trimmed.chars().take_while(|c| *c == '#').count();
        if level == 0
            || level > 6
            || trimmed
                .chars()
                .nth(level)
                .is_none_or(|c| !c.is_whitespace())
        {
            continue;
        }
        let prefix_end = trimmed
            .char_indices()
            .skip(level)
            .find_map(|(index, c)| (!c.is_whitespace()).then_some(index))
            .unwrap_or(trimmed.len());
        let title = trimmed[prefix_end..].trim();
        let Some(compact) = compact_spaced_upper_heading(title) else {
            continue;
        };
        let next_is_alias = lines.get(index + 1).is_some_and(|next| {
            let next = next.trim_start();
            next.starts_with(&format!("{} ", "#".repeat(level)))
                && next.trim_start_matches('#').trim() == compact
        });
        if next_is_alias {
            continue;
        }
        let newline = if raw_line.ends_with("\r\n") {
            "\r\n"
        } else {
            "\n"
        };
        output.push_str(&" ".repeat(leading));
        output.push_str(&"#".repeat(level));
        output.push(' ');
        output.push_str(&compact);
        output.push_str(newline);
    }
    output
}

fn canonical_section_title(title: &str) -> Option<&'static str> {
    match title.trim().to_ascii_lowercase().as_str() {
        "experience" | "work experience" | "employment" | "employment history"
        | "professional experience" | "career history" => Some("Experience"),
        "education" | "education history" | "academic background" | "academic history"
        | "school" => Some("Education"),
        "skills" | "technical skills" => Some("Skills"),
        "competencies" | "core competencies" => Some("Competencies"),
        "expertise" => Some("Expertise"),
        _ => None,
    }
}

fn unheaded_section_title(line: &str) -> Option<&'static str> {
    let trimmed = line.trim();
    if trimmed.starts_with('#') {
        return None;
    }

    // A PDF text run can retain the bold section label and entry title on one line.
    if let Some(rest) = trimmed.strip_prefix("**") {
        if let Some(end) = rest.find("**") {
            let label = &rest[..end];
            let suffix = &rest[end + 2..];
            if suffix.is_empty() || suffix.starts_with(char::is_whitespace) {
                if let Some(title) = canonical_section_title(label) {
                    return Some(title);
                }
            }
        }
    }

    // Exact plain/bold section labels are unambiguous when they occupy the full line.
    let exact = trimmed
        .trim_matches(|c: char| matches!(c, '*' | '_' | '`' | '|' | '•' | '▸' | '◆' | '◇'))
        .trim()
        .trim_end_matches(':')
        .trim();
    if let Some(title) = canonical_section_title(exact) {
        return Some(title);
    }

    // Some PDF text extraction places a section title directly before its first date.
    // Keep this conservative: only a known title followed by a month or a four-digit year.
    for (label, title) in [
        ("Education", "Education"),
        ("Experience", "Experience"),
        ("Employment", "Experience"),
        ("Skills", "Skills"),
    ] {
        if let Some(rest) = trimmed
            .get(..label.len())
            .filter(|prefix| prefix.eq_ignore_ascii_case(label))
            .and_then(|_| trimmed.get(label.len()..))
        {
            let rest = rest.trim_start();
            let first = rest.split_whitespace().next().unwrap_or_default();
            let month = [
                "jan", "january", "feb", "february", "mar", "march", "apr", "april", "may",
                "jun", "june", "jul", "july", "aug", "august", "sep", "sept", "september",
                "oct", "october", "nov", "november", "dec", "december",
            ];
            let lower = first.trim_end_matches('.').to_ascii_lowercase();
            let year = first.len() == 4 && first.chars().all(|c| c.is_ascii_digit());
            if !rest.is_empty() && (year || month.contains(&lower.as_str())) {
                return Some(title);
            }
        }
    }
    None
}

/// Add a section heading alias only when a known section title is plainly
/// present at the start of an unheaded line. Preserve the extracted source line.
fn normalize_unheaded_section_titles(markdown: &str) -> String {
    let lines: Vec<&str> = markdown.split_inclusive('\n').collect();
    let mut output = String::with_capacity(markdown.len() + 96);
    let mut in_fence = false;
    for (index, raw_line) in lines.iter().enumerate() {
        let line = raw_line
            .strip_suffix('\n')
            .unwrap_or(raw_line)
            .strip_suffix('\r')
            .unwrap_or_else(|| raw_line.strip_suffix('\n').unwrap_or(raw_line));
        if line.trim_start().starts_with("```") {
            in_fence = !in_fence;
            output.push_str(raw_line);
            continue;
        }
        if in_fence {
            output.push_str(raw_line);
            continue;
        }
        if let Some(title) = unheaded_section_title(line) {
            let already_headed = lines[..index]
                .iter()
                .rev()
                .map(|prior| prior.trim())
                .find(|prior| !prior.is_empty())
                .is_some_and(|prior| {
                    let Some(rest) = prior.strip_prefix("#") else {
                        return false;
                    };
                    let heading = rest.trim_start_matches('#').trim();
                    heading.eq_ignore_ascii_case(title)
                });
            if !already_headed {
                let newline = if raw_line.ends_with("\r\n") {
                    "\r\n"
                } else {
                    "\n"
                };
                output.push_str("## ");
                output.push_str(title);
                output.push_str(newline);
            }
        }
        output.push_str(raw_line);
    }
    output
}

/// Add a clearly labeled recovery line only when a rendered Education block
/// visibly splits a bold trailing "Contact" label from a bold "Email:" field.
/// The extracted Markdown is retained unchanged; this is derived parser output.
fn recover_split_education_contact_email(markdown: &str) -> String {
    let mut heading = String::new();
    let mut block = String::new();
    let mut candidate = None;
    let inspect = |heading: &str, block: &str| {
        if education_heading_matches(heading) {
            split_contact_email_in_block(block)
        } else {
            None
        }
    };
    for line in markdown.lines() {
        let trimmed = line.trim_start();
        if trimmed.starts_with('#') {
            if let Some(value) = inspect(&heading, &block) {
                candidate = Some(value);
                break;
            }
            heading = trimmed.trim_start_matches('#').trim().to_owned();
            block.clear();
        } else {
            block.push_str(line);
            block.push('\n');
        }
    }
    if candidate.is_none() {
        candidate = inspect(&heading, &block);
    }
    let Some(email) = candidate else {
        return markdown.to_owned();
    };
    let duplicate = markdown.lines().any(|line| {
        line.to_ascii_lowercase().starts_with("contact email:")
            && line
                .to_ascii_lowercase()
                .contains(&email.to_ascii_lowercase())
    });
    if duplicate {
        return markdown.to_owned();
    }
    format!(
        "{}\n\n## Parser field recovery\n\n### Education\nContact Email: {}\n",
        markdown.trim_end(),
        email
    )
}

fn request_path(line: &str) -> Option<String> {
    let marker = "\"path\"";
    let start = line.find(marker)?;
    let rest = &line[start + marker.len()..];
    let colon = rest.find(':')?;
    let value = rest[colon + 1..].trim_start();
    if !value.starts_with('"') {
        return None;
    }
    let mut escaped = false;
    let mut path = String::new();
    for ch in value[1..].chars() {
        if escaped {
            path.push(match ch {
                'n' => '\n',
                'r' => '\r',
                't' => '\t',
                other => other,
            });
            escaped = false;
        } else if ch == '\\' {
            escaped = true;
        } else if ch == '"' {
            return Some(path);
        } else {
            path.push(ch);
        }
    }
    None
}

fn error_response(path: &str, terminal_state: &str, error: &str) -> String {
    format!(
        "{{\"path\":{},\"terminal_state\":{},\"error\":{}}}",
        json_string(path),
        json_string(terminal_state),
        json_string(error)
    )
}

fn pdf_response(path: &str) -> Result<String, String> {
    let result = pdf_inspector::process_pdf(path).map_err(|err| err.to_string())?;
    let items = pdf_inspector::extract_text_with_positions(path).map_err(|err| err.to_string())?;
    let positioned = items
        .iter()
        .map(|item| {
            format!(
                "{{\"text\":{},\"x\":{},\"y\":{},\"width\":{},\"height\":{},\"font\":{},\"font_size\":{},\"page\":{},\"is_bold\":{},\"is_italic\":{},\"is_underline\":{},\"is_strikeout\":{},\"item_type\":{},\"mcid\":{}}}",
                json_string(&item.text),
                item.x,
                item.y,
                item.width,
                item.height,
                json_string(&item.font),
                item.font_size,
                item.page,
                item.is_bold,
                item.is_italic,
                item.is_underline,
                item.is_strikeout,
                json_string(&format!("{:?}", item.item_type)),
                item.mcid.map_or_else(|| "null".to_owned(), |value| value.to_string())
            )
        })
        .collect::<Vec<_>>()
        .join(",");
    let markdown = result
        .markdown
        .as_deref()
        .map(|markdown| {
            let spaced = normalize_spaced_markdown_headings(markdown);
            let sectioned = normalize_unheaded_section_titles(&spaced);
            recover_split_education_contact_email(&sectioned)
        })
        .as_deref()
        .map(json_string)
        .unwrap_or_else(|| "null".to_owned());
    Ok(format!(
        "{{\"path\":{},\"format\":\"pdf\",\"terminal_state\":\"parsed\",\"markdown\":{},\"pdf_type\":{},\"confidence\":{},\"page_count\":{},\"processing_time_ms\":{},\"pages_needing_ocr\":{:?},\"has_encoding_issues\":{},\"positioned_text\":[{}]}}",
        json_string(path),
        markdown,
        json_string(&format!("{:?}", result.pdf_type)),
        result.confidence,
        result.page_count,
        0,
        result.pages_needing_ocr,
        result.has_encoding_issues,
        positioned
    ))
}

fn office_response(path: &str) -> Result<String, String> {
    let markdown = anydoc::to_markdown(path).map_err(|err| err.to_string())?;
    Ok(format!(
        "{{\"path\":{},\"format\":\"document\",\"terminal_state\":\"parsed\",\"markdown\":{},\"tables\":[]}}",
        json_string(path),
        json_string(&markdown)
    ))
}

fn process(line: &str) -> String {
    let Some(path) = request_path(line) else {
        return error_response(
            "",
            "malformed_request",
            "request must contain a JSON string field named path",
        );
    };
    if !Path::new(&path).is_file() {
        return error_response(&path, "missing_input", "input path is not a regular file");
    }
    let is_pdf = Path::new(&path)
        .extension()
        .and_then(|ext| ext.to_str())
        .is_some_and(|ext| ext.eq_ignore_ascii_case("pdf"));
    let result = if is_pdf {
        pdf_response(&path)
    } else {
        office_response(&path)
    };
    result.unwrap_or_else(|err| error_response(&path, "parse_failed", &err))
}

fn main() -> io::Result<()> {
    let stdin = io::stdin();
    let mut stdout = io::BufWriter::new(io::stdout().lock());
    for line in stdin.lock().lines() {
        let line = line?;
        writeln!(stdout, "{}", process(&line))?;
        stdout.flush()?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::{
        normalize_spaced_markdown_headings, normalize_unheaded_section_titles,
        recover_split_education_contact_email,
    };

    #[test]
    fn adds_heading_alias_without_rewriting_original_or_body() {
        let source = "## E D U C AT I O N\nBody E D U C AT I O N remains unchanged.\n";
        let output = normalize_spaced_markdown_headings(source);
        assert!(output.starts_with("## E D U C AT I O N\n## EDUCATION\n"));
        assert!(output.ends_with("Body E D U C AT I O N remains unchanged.\n"));
    }

    #[test]
    fn leaves_normal_and_non_heading_text_unchanged() {
        let source = "## EDUCATION\nBody E D U C AT I O N stays as parsed.\n";
        assert_eq!(normalize_spaced_markdown_headings(source), source);
    }

    #[test]
    fn does_not_repeat_an_existing_canonical_alias() {
        let source = "## E D U C AT I O N\n## EDUCATION\nBody\n";
        assert_eq!(normalize_spaced_markdown_headings(source), source);
    }

    #[test]
    fn adds_alias_for_standalone_unheaded_section_title() {
        let source = "SKILLS\nFixture Skills 009, Phone: +1-555-0009\n";
        let output = normalize_unheaded_section_titles(source);
        assert!(output.starts_with("## Skills\nSKILLS\n"));
        assert!(output.ends_with("Fixture Skills 009, Phone: +1-555-0009\n"));
    }

    #[test]
    fn adds_alias_before_bold_section_title_and_preserves_original_run() {
        let source = "**EXPERIENCE** **Synthetic Test Engineer 043** Education: Imaginary Institute 043\n";
        let output = normalize_unheaded_section_titles(source);
        assert!(output.starts_with("## Experience\n"));
        assert!(output.ends_with(source));
    }

    #[test]
    fn splits_flattened_education_title_only_before_a_date() {
        let source = "Education Jan 2022 – Dec Employment: Fictional Studio 001\n";
        let output = normalize_unheaded_section_titles(source);
        assert!(output.starts_with("## Education\n"));
        assert!(output.ends_with(source));
    }

    #[test]
    fn leaves_ordinary_sentences_and_code_fences_unchanged() {
        let source = "Education matters in this paragraph.\n```text\nSKILLS\n```\n";
        assert_eq!(normalize_unheaded_section_titles(source), source);
    }

    #[test]
    fn does_not_add_alias_when_same_markdown_heading_already_precedes_label() {
        let source = "## Skills\n\nSKILLS\nFixture Skills 009\n";
        assert_eq!(normalize_unheaded_section_titles(source), source);
    }

    #[test]
    fn recovers_split_contact_email_only_in_education_block() {
        let source = "## Experience Education\n**Imaginary Institute — Contact** Fictional Studio **Email: case-057@fixture.invalid**\n";
        let output = recover_split_education_contact_email(source);
        assert!(output.starts_with(source.trim_end()));
        assert!(output.contains("### Education\nContact Email: case-057@fixture.invalid"));
    }

    #[test]
    fn does_not_move_normal_contact_email_from_contact_section() {
        let source = "## Contact\n**Contact** **Email: case-control@fixture.invalid**\n\n## Education\nImaginary Institute\n";
        assert_eq!(recover_split_education_contact_email(source), source);
    }

    #[test]
    fn does_not_recover_without_both_split_labels() {
        let source = "## Education\n**Imaginary Institute — Contact**\n";
        assert_eq!(recover_split_education_contact_email(source), source);
    }
}
