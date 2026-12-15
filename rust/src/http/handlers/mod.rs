pub mod api;
pub mod dashboard;
pub mod orders;
pub mod products;
pub mod reports;

/// A positive integer id from a route segment; anything else is no record.
pub fn parse_id(segment: &str) -> Option<u64> {
    if segment.is_empty() || !segment.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }

    segment.parse().ok().filter(|id| *id > 0)
}

/// A query parameter read as PHP's `(int)` cast reads it (`7abc` is 7, `abc` is 0), or `default` when it's absent
/// or empty, so out-of-range and odd values clamp the same way in every application.
pub fn php_int(value: Option<&str>, default: i64) -> i64 {
    let Some(value) = value.map(str::trim).filter(|value| !value.is_empty()) else {
        return default;
    };
    let (negative, digits) = match value.as_bytes()[0] {
        b'-' => (true, &value[1..]),
        b'+' => (false, &value[1..]),
        _ => (false, value),
    };
    let digits = &digits[..digits.bytes().take_while(u8::is_ascii_digit).count()];
    let number = digits.parse::<i64>().unwrap_or(if digits.is_empty() { 0 } else { i64::MAX });

    if negative { -number } else { number }
}
