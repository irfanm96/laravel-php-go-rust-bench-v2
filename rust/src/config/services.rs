use laravel::config::Section;

/// The other services the application calls.
#[derive(Clone, Section)]
pub struct Services {
    /// The payment service that `GET /api/payments/{id}` waits for: the load tester plays it (`lbench --payments`).
    #[env("PAYMENTS_URL", default = "http://127.0.0.1:9400")]
    pub payments_url: String,
}
