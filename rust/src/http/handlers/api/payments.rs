use laravel::http::client;
use laravel::prelude::*;
use serde::{Deserialize, Serialize};

use super::message;
use crate::config::services::Services;
use crate::http::handlers::parse_id;

#[derive(Deserialize)]
struct Payment {
    status: String,
    amount_cents: i64,
}

#[derive(Serialize)]
struct Answer {
    order_id: u64,
    status: String,
    amount_cents: i64,
}

/// `GET /api/payments/{id}`: waits for another service, which takes its time (`SPEC.md`).
pub async fn show(Params(payment): Params<String>) -> laravel::Result<Response> {
    let Some(id) = parse_id(&payment) else {
        return Ok(message(StatusCode::NOT_FOUND, "Not found."));
    };

    let url = format!("{}/payments/{id}", laravel::config().section::<Services>().payments_url);
    let Payment { status, amount_cents } = client::get(&url).ensure_successful().await?.json()?;

    Ok(Json(Answer { order_id: id, status, amount_cents }).into_response())
}
