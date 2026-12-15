use std::collections::{BTreeMap, HashMap};

use laravel::axum::body::Bytes;
use laravel::axum::http::{HeaderMap, header};
use laravel::db;
use laravel::prelude::*;
use serde::Serialize;
use serde_json::Value;

use super::message;

const MAX_ITEMS: usize = 10;
const MAX_QUANTITY: u64 = 20;

struct Line {
    product_id: u64,
    quantity: u64,
}

struct NewItem {
    order_id: u64,
    product_id: u64,
    quantity: u64,
    unit_price_cents: u64,
}

#[derive(Serialize)]
struct Created {
    id: u64,
    total_cents: u64,
}

#[derive(Serialize)]
struct Taken {
    product_id: u64,
    quantity: u64,
}

/// `POST /api/orders`: `{"customer_id": 1, "items": [{"product_id": 1, "quantity": 2}]}`.
///
/// It takes the raw body rather than `Request`: Laravel's `Request` extractor answers a malformed JSON body with a
/// `400` before the handler runs, where the benchmark answers every invalid input with a `422`.
pub async fn store(headers: HeaderMap, body: Bytes) -> laravel::Result<Response> {
    // As Laravel PHP's `$request->input()`, read the body only when it says it's JSON...
    let body: &[u8] = if is_json(&headers) { &body } else { &[] };
    let (customer_id, lines) = match parse(body) {
        Ok(input) => input,
        Err(error) => return Ok(message(StatusCode::UNPROCESSABLE_ENTITY, error)),
    };

    // Everything that can be read or checked happens before the transaction, so it stays short...
    let customer = db::query!("SELECT id FROM customers WHERE id = {customer_id}").scalar::<u64>().await?;
    if customer.is_none() {
        return Ok(message(StatusCode::UNPROCESSABLE_ENTITY, "Unknown customer."));
    }

    let mut quantities: BTreeMap<u64, u64> = BTreeMap::new();
    for line in &lines {
        *quantities.entry(line.product_id).or_default() += line.quantity;
    }
    let product_ids: Vec<u64> = quantities.keys().copied().collect();
    let prices: HashMap<u64, u64> = db::query!("SELECT id, price_cents FROM products WHERE id IN ({...product_ids})")
        .select_as::<(u64, u64)>()
        .await?
        .into_iter()
        .collect();
    if prices.len() != product_ids.len() {
        return Ok(message(StatusCode::UNPROCESSABLE_ENTITY, "Unknown product."));
    }

    let total_cents: u64 = quantities.iter().map(|(id, quantity)| prices[id] * quantity).sum();
    let taken: Vec<Taken> =
        quantities.iter().map(|(&product_id, &quantity)| Taken { product_id, quantity }).collect();
    let taken = serde_json::to_string(&taken)?;
    let (lines, prices, taken) = (&lines, &prices, taken.as_str());

    let id = db::transaction_with_attempts(3, async |tx| {
        let order_id = db::query!(
            tx,
            "INSERT INTO orders (customer_id, status, total_cents, created_at)
        VALUES ({customer_id}, 'paid', {total_cents}, '2026-12-01 00:00:00')"
        )
        .insert_returning_id()
        .await?
        .or_abort(500)?;
        let order_id = u64::try_from(order_id)?;

        let items: Vec<NewItem> = lines
            .iter()
            .map(|line| NewItem {
                order_id,
                product_id: line.product_id,
                quantity: line.quantity,
                unit_price_cents: prices[&line.product_id],
            })
            .collect();
        db::query!(
            tx,
            "INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents)
             VALUES {...items(order_id, product_id, quantity, unit_price_cents)}"
        )
        .insert()
        .await?;

        // One statement for the whole order. The products come sorted by id, so two orders never wait on each other...
        db::query!(
            tx,
            "UPDATE JSON_TABLE({taken}, '$[*]' COLUMNS (product_id INT UNSIGNED PATH '$.product_id',
            quantity INT PATH '$.quantity')) i
        STRAIGHT_JOIN products p ON p.id = i.product_id
        SET p.stock = p.stock - i.quantity"
        )
        .update()
        .await?;

        Ok(order_id)
    })
    .await?;

    Ok((StatusCode::CREATED, Json(Created { id, total_cents })).into_response())
}

fn is_json(headers: &HeaderMap) -> bool {
    headers
        .get(header::CONTENT_TYPE)
        .and_then(|value| value.to_str().ok())
        .is_some_and(|value| value.contains("/json") || value.contains("+json"))
}

const INVALID_ORDER: &str = "customer_id and 1 to 10 items are required.";
const INVALID_ITEM: &str = "Each item needs a product_id and a quantity of 1 to 20.";

/// The same checks, in the same order and with the same messages, as the PHP application.
fn parse(body: &[u8]) -> Result<(u64, Vec<Line>), &'static str> {
    let input: Value = serde_json::from_slice(body).unwrap_or(Value::Null);
    let customer_id = input.get("customer_id").and_then(positive_integer);
    let items = input.get("items").and_then(Value::as_array);
    let (Some(customer_id), Some(items)) = (customer_id, items) else {
        return Err(INVALID_ORDER);
    };
    if items.is_empty() || items.len() > MAX_ITEMS {
        return Err(INVALID_ORDER);
    }

    let lines = items
        .iter()
        .map(|item| {
            let product_id = item.get("product_id").and_then(positive_integer);
            let quantity = item.get("quantity").and_then(positive_integer).filter(|quantity| *quantity <= MAX_QUANTITY);

            match (product_id, quantity) {
                (Some(product_id), Some(quantity)) => Ok(Line { product_id, quantity }),
                _ => Err(INVALID_ITEM),
            }
        })
        .collect::<Result<Vec<_>, &'static str>>()?;

    Ok((customer_id, lines))
}

/// A JSON integer of at least 1 (not a string, not `1.0`), within the columns' `INT UNSIGNED` range.
fn positive_integer(value: &Value) -> Option<u64> {
    value.as_u64().filter(|id| (1..=u64::from(u32::MAX)).contains(id))
}
