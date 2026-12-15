use laravel::db;
use laravel::inertia::{self, Page, props};
use laravel::prelude::*;
use serde::Serialize;

use super::php_int;

const PER_PAGE: usize = 25;

#[laravel::query]
pub struct ProductFilters {
    #[default]
    q: String,
    after_id: Option<String>,
    #[default]
    after_name: String,
}

#[derive(Serialize, db::FromRow)]
struct Product {
    id: u64,
    sku: String,
    name: String,
    category: String,
    price_cents: i64,
    stock: i64,
}

#[derive(Serialize)]
struct Cursor {
    id: u64,
    name: String,
}

#[derive(Serialize)]
struct ProductPage {
    data: Vec<Product>,
    per_page: usize,
    total: Option<i64>,
    next: Option<Cursor>,
}

/// The 25 products after a cursor, in id order, or in name order when searching for a name prefix.
pub async fn index(Query(filters): Query<ProductFilters>) -> laravel::Result<Page> {
    let q = filters.q.trim().to_owned();
    let after_id = php_int(filters.after_id.as_deref(), 0).max(0);
    let after_name = filters.after_name;

    let (mut data, total) = if q.is_empty() {
        let data = db::query!(
            "SELECT p.id, p.sku, p.name, c.name AS category, p.price_cents, p.stock
        FROM products p JOIN categories c ON c.id = p.category_id
        WHERE p.id > {after_id}
        ORDER BY p.id LIMIT 26"
        )
        .select_as::<Product>()
        .await?;
        let total = db::query!("SELECT total FROM table_counts WHERE name = 'products'").scalar::<i64>().await?;

        (data, total)
    } else {
        // A prefix match on the literal text, so `%` and `_` in the search don't act as wildcards...
        let pattern = format!("{}%", q.replace('\\', "\\\\").replace('%', "\\%").replace('_', "\\_"));
        let data = db::query!(
            "SELECT p.id, p.sku, p.name, c.name AS category, p.price_cents, p.stock
        FROM products p JOIN categories c ON c.id = p.category_id
        WHERE p.name LIKE {pattern} AND p.name >= {after_name} AND (p.name > {after_name} OR p.id > {after_id})
        ORDER BY p.name, p.id LIMIT 26"
        )
        .select_as::<Product>()
        .await?;

        (data, None)
    };

    let more = data.len() > PER_PAGE;
    data.truncate(PER_PAGE);
    let next = data.last().filter(|_| more).map(|last| Cursor { id: last.id, name: last.name.clone() });

    Ok(inertia::render("Products/Index", props! {
        q,
        products => ProductPage { data, per_page: PER_PAGE, total, next },
    }))
}
