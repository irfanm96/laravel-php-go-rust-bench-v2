//! Values every application of the benchmark shares (see `SPEC.md`).

/// `props.app.name`.
pub const APP_NAME: &str = "rust";

/// `props.app.framework`.
pub fn framework() -> String {
    format!("Laravel for Rust {}", laravel::VERSION)
}
