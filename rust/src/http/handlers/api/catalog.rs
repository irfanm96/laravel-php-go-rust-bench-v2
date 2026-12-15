use std::collections::BTreeMap;

use laravel::prelude::*;
use serde::Serialize;

use crate::http::handlers::php_int;

const ROWS: i64 = 500;

const WORDS: [&str; 20] = [
    "Ultra", "Classic", "Smart", "Eco", "Pro", "Mini", "Max", "Fresh", "Prime", "Urban", "Royal", "Swift", "Bright",
    "Pure", "Nova", "Solid", "Lunar", "Coral", "Amber", "Arctic",
];

const NOUNS: [&str; 20] = [
    "Kettle", "Lamp", "Chair", "Bottle", "Backpack", "Charger", "Speaker", "Mug", "Blender", "Towel", "Notebook",
    "Headphones", "Jacket", "Sneakers", "Watch", "Wallet", "Pillow", "Toaster", "Fan", "Mixer",
];

#[laravel::query]
pub struct CatalogFilters {
    page: Option<String>,
}

#[derive(Serialize)]
struct Product {
    id: i64,
    sku: String,
    name: String,
    category: String,
    price_cents: i64,
    stock: i64,
}

#[derive(Serialize)]
struct Category {
    category: String,
    products: i64,
    value_cents: i64,
}

#[derive(Serialize)]
struct Catalog {
    page: i64,
    total: usize,
    data: Vec<Product>,
    categories: Vec<Category>,
}

/// `GET /api/catalog`: builds, filters, sorts and groups 500 products. The same work in every language, without the
/// database (`SPEC.md`).
pub async fn show(Query(filters): Query<CatalogFilters>) -> laravel::Result<Response> {
    let page = php_int(filters.page.as_deref(), 1).clamp(1, 100);

    let mut products: Vec<Product> = (1..=ROWS)
        .map(|i| (page - 1) * ROWS + i)
        .filter(|id| 100 + id % 400 >= 200)
        .map(|id| {
            let category = 1 + id % 50;

            Product {
                id,
                sku: format!("SKU-{id:06}"),
                name: format!("{} {} {id}", pick(&WORDS, id * 7), pick(&NOUNS, id * 13)),
                category: format!("{}s {category:02}", pick(&NOUNS, category - 1)),
                price_cents: 199 + (id * 7919) % 99800,
                stock: 100 + id % 400,
            }
        })
        .collect();
    products.sort_unstable_by_key(|product| (product.price_cents, product.id));

    let mut grouped: BTreeMap<&str, (i64, i64)> = BTreeMap::new();
    for product in &products {
        let (count, value) = grouped.entry(&product.category).or_default();
        *count += 1;
        *value += product.price_cents * product.stock;
    }
    let categories = grouped
        .into_iter()
        .map(|(category, (products, value_cents))| Category { category: category.to_owned(), products, value_cents })
        .collect();

    let total = products.len();
    products.truncate(100);

    Ok(Json(Catalog { page, total, data: products, categories }).into_response())
}

fn pick(list: &[&'static str; 20], n: i64) -> &'static str {
    list[usize::try_from(n % 20).unwrap_or(0)]
}
