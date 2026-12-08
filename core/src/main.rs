use std::io::{self, BufRead, Write};

use ktory_core_host::reply_line;

fn main() -> io::Result<()> {
    let mut input = io::stdin().lock();
    let mut output = io::stdout().lock();
    let mut skip_lf = false;
    let mut line = Vec::new();
    while read_line(&mut input, &mut line, &mut skip_lf)? {
        output.write_all(reply_line(&line).as_bytes())?;
        output.flush()?;
        line.clear();
    }
    Ok(())
}

// Console.ReadLine accepts LF, CRLF and CR, including a final unterminated line.
fn read_line(input: &mut impl BufRead, line: &mut Vec<u8>, skip_lf: &mut bool) -> io::Result<bool> {
    loop {
        let bytes = input.fill_buf()?;
        if bytes.is_empty() {
            return Ok(!line.is_empty());
        }
        if std::mem::take(skip_lf) && bytes[0] == b'\n' {
            input.consume(1);
            continue;
        }
        if let Some(end) = bytes.iter().position(|&b| matches!(b, b'\r' | b'\n')) {
            line.extend_from_slice(&bytes[..end]);
            *skip_lf = bytes[end] == b'\r';
            input.consume(end + 1);
            return Ok(true);
        }
        let len = bytes.len();
        line.extend_from_slice(bytes);
        input.consume(len);
    }
}
