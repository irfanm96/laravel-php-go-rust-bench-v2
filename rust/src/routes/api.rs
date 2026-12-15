use laravel::prelude::*;

use crate::http::handlers::api;

/// Stateless (`api` group): no session, no cookies, no CSRF. Laravel adds the `/api` prefix.
pub fn routes(route: &mut Router) {
    route.get("/catalog", api::catalog::show);
    route.get("/customers/{customer}", api::customers::show);
    route.get("/reports/orders", api::reports::orders);
    route.get("/payments/{payment}", api::payments::show);
    route.post("/orders", api::orders::store);
}
