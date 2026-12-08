//! The Core JSON reader supplies values. This scanner reproduces the UTF-8
//! token boundaries and error paths of System.Text.Json on rejected frames.

use ktory_core::json::Json;

use super::{WireRequest, integer};

const REQUEST: &str = "KtoryLab.Preview.PreviewRequest";
const OPEN_CONTAINER: &str = "Expected depth to be zero at the end of the JSON payload. There is an open JSON object or array that should be closed.";
const AFTER_VALUE: &str = "is invalid after a value. Expected either ',', '}', or ']'.";
const NUMBER_END: &str = "is an invalid end of a number. Expected a delimiter.";
const AFTER_COMMA: &str =
    "Expected start of a property name or value, but instead reached end of data.";

pub(super) fn decode(line: &str) -> Result<WireRequest, String> {
    Scanner { line, offset: 0 }.request()
}

struct Scanner<'a> {
    line: &'a str,
    offset: usize,
}

#[derive(Clone, Copy)]
enum Token<'a> {
    Object,
    Array,
    Scalar(&'a str),
}

impl<'a> Scanner<'a> {
    fn request(&mut self) -> Result<WireRequest, String> {
        let mut request = WireRequest::new();
        self.whitespace();
        if self.peek().is_none() {
            return Err(self.error("The input does not contain any JSON tokens. Expected the input to start with a valid JSON token, when isFinalBlock is true.", "$"));
        }
        match self.token("$", 0)? {
            Token::Object => {
                if !self.take(b'}') {
                    loop {
                        let raw = self.property("$")?;
                        let name = string(raw).ok_or_else(|| self.conversion(REQUEST, "$"))?;
                        let path = property_path(&name);
                        self.whitespace();
                        let start = self.offset;
                        let value = self.token(&path, 1)?;
                        if name == "choicePath" && matches!(value, Token::Array) {
                            request.request.choice_path = self.choice_path(&path)?;
                        } else if matches!(name.as_str(), "externalSections" | "sharedSpeakers") {
                            self.skip(value, &path, 1)?;
                            let value = Json::parse(&self.line[start..self.offset])
                                .map_err(|_| self.conversion(REQUEST, &path))?;
                            request
                                .set(&name, value)
                                .map_err(|_| self.conversion(REQUEST, &path))?;
                        } else if matches!(
                            name.as_str(),
                            "id" | "text"
                                | "mode"
                                | "project"
                                | "entryBlock"
                                | "targetLine"
                                | "choicePath"
                                | "locale"
                                | "secondaryLocale"
                                | "extraSteps"
                        ) {
                            let kind = if name == "choicePath" {
                                "System.Int32[]"
                            } else {
                                REQUEST
                            };
                            let conversion = || self.conversion(kind, &path);
                            let value = match value {
                                Token::Scalar(raw) if raw.starts_with('"') => {
                                    string(raw).map(Json::from).ok_or_else(conversion)?
                                }
                                Token::Scalar(raw) => Json::parse(raw).map_err(|_| conversion())?,
                                _ => return Err(conversion()),
                            };
                            request.set(&name, value).map_err(|_| conversion())?;
                        } else {
                            self.skip(value, &path, 1)?;
                        }
                        if self.close_or_comma(b'}', "$")? {
                            break;
                        }
                    }
                }
            }
            Token::Scalar("null") => {
                self.end()?;
                return Err("Expected a JSON request object.".into());
            }
            _ => return Err(self.conversion(REQUEST, "$")),
        }
        self.end()?;
        Ok(request)
    }

    fn choice_path(&mut self, path: &str) -> Result<Vec<i32>, String> {
        let mut values = Vec::new();
        let mut index_path = format!("{path}[0]");
        self.whitespace();
        if self.take(b']') {
            return Ok(values);
        }
        loop {
            let token = self.token(&index_path, 2)?;
            let value = match token {
                Token::Scalar(raw) => Json::parse(raw).ok().and_then(|value| integer(&value).ok()),
                _ => None,
            }
            .ok_or_else(|| self.conversion("System.Int32", &index_path))?;
            values.push(value);
            index_path = format!("{path}[{}]", values.len());
            if self.close_or_comma(b']', &index_path)? {
                return Ok(values);
            }
        }
    }

    fn skip(&mut self, token: Token<'_>, path: &str, depth: usize) -> Result<(), String> {
        let (end, object) = match token {
            Token::Object => (b'}', true),
            Token::Array => (b']', false),
            Token::Scalar(_) => return Ok(()),
        };
        self.whitespace();
        if self.take(end) {
            return Ok(());
        }
        loop {
            if object {
                self.property(path)?;
            }
            let value = self.token(path, depth + 1)?;
            self.skip(value, path, depth + 1)?;
            if self.close_or_comma(end, path)? {
                return Ok(());
            }
        }
    }

    fn peek(&self) -> Option<u8> {
        self.line.as_bytes().get(self.offset).copied()
    }

    fn take(&mut self, byte: u8) -> bool {
        if self.peek() != Some(byte) {
            return false;
        }
        self.offset += 1;
        true
    }

    fn whitespace(&mut self) {
        while matches!(self.peek(), Some(b' ' | b'\t')) {
            self.offset += 1;
        }
    }

    fn after_comma(&self) -> bool {
        self.line.as_bytes()[..self.offset]
            .iter()
            .rev()
            .find(|&&byte| !matches!(byte, b' ' | b'\t'))
            == Some(&b',')
    }

    fn error(&self, message: impl AsRef<str>, path: &str) -> String {
        format!(
            "{} Path: {path} | LineNumber: 0 | BytePositionInLine: {}.",
            message.as_ref(),
            self.offset
        )
    }

    fn conversion(&self, kind: &str, path: &str) -> String {
        self.error(
            format!("The JSON value could not be converted to {kind}."),
            path,
        )
    }

    fn invalid_byte(&self, suffix: &str, path: &str) -> String {
        let byte = self.peek().expect("diagnostic at a byte");
        let value = if byte.is_ascii_graphic() || byte == b' ' {
            char::from(byte).to_string()
        } else {
            format!("0x{byte:02X}")
        };
        self.error(format!("'{value}' {suffix}"), path)
    }

    fn end(&mut self) -> Result<(), String> {
        self.whitespace();
        if self.peek().is_some() {
            return Err(self.invalid_byte(
                "is invalid after a single JSON value. Expected end of data.",
                "$",
            ));
        }
        Ok(())
    }

    fn property(&mut self, path: &str) -> Result<&'a str, String> {
        self.whitespace();
        match self.peek() {
            Some(b'"') => {}
            Some(b'/') if !self.after_comma() => return Err(self.invalid_byte(AFTER_VALUE, path)),
            Some(_) => {
                return Err(self.invalid_byte(
                    "is an invalid start of a property name. Expected a '\"'.",
                    path,
                ));
            }
            None => return Err(self.error(OPEN_CONTAINER, path)),
        }
        let start = self.offset;
        self.string_token(path)?;
        let end = self.offset;
        self.whitespace();
        if !self.take(b':') {
            return Err(if self.peek().is_none() {
                self.error("Expected a value, but instead reached end of data.", path)
            } else {
                self.invalid_byte("is invalid after a property name. Expected a ':'.", path)
            });
        }
        Ok(&self.line[start..end])
    }

    fn close_or_comma(&mut self, end: u8, path: &str) -> Result<bool, String> {
        self.whitespace();
        if self.take(end) {
            return Ok(true);
        }
        if self.peek().is_none() {
            return Err(self.error(OPEN_CONTAINER, path));
        }
        if matches!(self.peek(), Some(b'}' | b']')) {
            return Err(self.invalid_byte("is invalid without a matching open.", path));
        }
        if !self.take(b',') {
            return Err(self.invalid_byte(AFTER_VALUE, path));
        }
        let comma = self.offset - 1;
        self.whitespace();
        if self.peek().is_none() {
            if self.offset == comma + 1 {
                self.offset = comma;
            }
            return Err(self.error(AFTER_COMMA, path));
        }
        if self.peek() == Some(end) {
            let kind = if end == b'}' { "object" } else { "array" };
            return Err(self.error(format!("The JSON {kind} contains a trailing comma at the end which is not supported in this mode. Change the reader options."), path));
        }
        Ok(false)
    }

    fn token(&mut self, path: &str, depth: usize) -> Result<Token<'a>, String> {
        self.whitespace();
        let start = self.offset;
        match self.peek() {
            Some(byte @ (b'{' | b'[')) => {
                let object = byte == b'{';
                if depth == 64 {
                    let kind = if object { "object" } else { "array" };
                    return Err(self.error(format!("The maximum configured depth of 64 has been exceeded. Cannot read next JSON {kind}."), path));
                }
                self.offset += 1;
                return Ok(if object { Token::Object } else { Token::Array });
            }
            Some(b'"') => self.string_token(path)?,
            Some(b't') => self.literal("true", path)?,
            Some(b'f') => self.literal("false", path)?,
            Some(b'n') => self.literal("null", path)?,
            Some(b'-' | b'0'..=b'9') => self.number(path, depth != 0)?,
            Some(b'/') if depth > 0 && !self.after_comma() => {
                return Err(self.invalid_byte(AFTER_VALUE, path));
            }
            Some(_) => return Err(self.invalid_byte("is an invalid start of a value.", path)),
            None => return Err(self.error(OPEN_CONTAINER, path)),
        }
        Ok(Token::Scalar(&self.line[start..self.offset]))
    }

    fn string_token(&mut self, path: &str) -> Result<(), String> {
        self.offset += 1;
        let eof = "Expected end of string, but instead reached end of data.";
        while let Some(byte) = self.peek() {
            match byte {
                b'"' => {
                    self.offset += 1;
                    return Ok(());
                }
                0..=31 => {
                    return Err(self.invalid_byte(
                        "is invalid within a JSON string. The string should be correctly escaped.",
                        path,
                    ));
                }
                b'\\' => {
                    self.offset += 1;
                    match self.peek() {
                        Some(b'u') => {
                            self.offset += 1;
                            for _ in 0..4 {
                                match self.peek() {
                                    Some(byte) if byte.is_ascii_hexdigit() => self.offset += 1,
                                    Some(_) => return Err(self.invalid_byte("is not a hex digit following '\\u' within a JSON string. The string should be correctly escaped.", path)),
                                    None => return Err(self.error(eof, path)),
                                }
                            }
                        }
                        Some(b'"' | b'\\' | b'/' | b'b' | b'f' | b'n' | b'r' | b't') => self.offset += 1,
                        Some(_) => return Err(self.invalid_byte("is an invalid escapable character within a JSON string. The string should be correctly escaped.", path)),
                        None => return Err(self.error(eof, path)),
                    }
                }
                _ => self.offset += 1,
            }
        }
        Err(self.error(eof, path))
    }

    fn literal(&mut self, literal: &str, path: &str) -> Result<(), String> {
        let start = self.offset;
        for byte in literal.bytes() {
            if !self.take(byte) {
                return Err(self.error(
                    format!(
                        "'{}' is an invalid JSON literal. Expected the literal '{literal}'.",
                        &self.line[start..]
                    ),
                    path,
                ));
            }
        }
        Ok(())
    }

    fn number(&mut self, path: &str, nested: bool) -> Result<(), String> {
        if self.take(b'-') {
            self.require_digit("a sign character ('+' or '-')", path)?;
        }
        if self.take(b'0') && matches!(self.peek(), Some(b'0'..=b'9')) {
            return Err(self.error(
                format!(
                    "Invalid leading zero before '{}'.",
                    char::from(self.peek().unwrap())
                ),
                path,
            ));
        }
        self.digits();
        let decimal = self.take(b'.');
        if decimal {
            self.require_digit("a decimal point ('.')", path)?;
            self.digits();
        }
        let exponent = self.take(b'e') || self.take(b'E');
        if exponent {
            if !self.take(b'+') {
                self.take(b'-');
            }
            self.require_digit("a sign character ('+' or '-')", path)?;
            self.digits();
        }
        match self.peek() {
            None if nested => {
                let last = char::from(self.line.as_bytes()[self.offset - 1]);
                Err(self.error(format!("'{last}' {NUMBER_END}"), path))
            }
            None | Some(b' ' | b'\t' | b',' | b'}' | b']' | b'/') => Ok(()),
            _ if decimal && !exponent => {
                Err(self.invalid_byte("is an invalid end of a number. Expected 'E' or 'e'.", path))
            }
            _ => Err(self.invalid_byte(NUMBER_END, path)),
        }
    }

    fn digits(&mut self) {
        while matches!(self.peek(), Some(b'0'..=b'9')) {
            self.offset += 1;
        }
    }

    fn require_digit(&self, after: &str, path: &str) -> Result<(), String> {
        match self.peek() {
            Some(b'0'..=b'9') => Ok(()),
            Some(_) => Err(self.invalid_byte(&format!("is invalid within a number, immediately after {after}. Expected a digit ('0'-'9')."), path)),
            None => Err(self.error("Expected a digit ('0'-'9'), but instead reached end of data.", path)),
        }
    }
}

fn string(raw: &str) -> Option<String> {
    // Validate pairs before handing the string to the Core JSON decoder.
    let mut bytes = raw.as_bytes().iter().copied();
    while let Some(byte) = bytes.next() {
        if byte == b'\\' && bytes.next() == Some(b'u') {
            let code = hex_unit(&mut bytes)?;
            if (0xd800..=0xdbff).contains(&code) {
                if bytes.next() != Some(b'\\')
                    || bytes.next() != Some(b'u')
                    || !(0xdc00..=0xdfff).contains(&hex_unit(&mut bytes)?)
                {
                    return None;
                }
            } else if (0xdc00..=0xdfff).contains(&code) {
                return None;
            }
        }
    }
    match Json::parse(raw).ok()? {
        Json::String(text) => Some(text),
        _ => None,
    }
}

fn hex_unit(bytes: &mut impl Iterator<Item = u8>) -> Option<u32> {
    (0..4).try_fold(0, |value, _| {
        Some(value * 16 + char::from(bytes.next()?).to_digit(16)?)
    })
}

fn property_path(name: &str) -> String {
    if name.chars().any(|c| {
        c.is_whitespace() || matches!(c, '.' | '\'' | '"' | '/' | '[' | ']' | '(' | ')' | '\\')
    }) {
        format!("$['{name}']")
    } else {
        format!("$.{name}")
    }
}
