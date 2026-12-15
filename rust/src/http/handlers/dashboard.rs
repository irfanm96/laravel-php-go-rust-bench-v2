use laravel::db;
use laravel::inertia::{self, Page, props};
use serde::Serialize;

#[derive(db::FromRow)]
struct Count {
    name: String,
    total: i64,
}

#[derive(Serialize)]
struct Counts {
    products: i64,
    customers: i64,
}

#[derive(Serialize, db::FromRow)]
struct LatestOrder {
    id: u64,
    customer_name: String,
    status: String,
    total_cents: i64,
    created_at: String,
}

pub async fn show() -> laravel::Result<Page> {
    let totals = db::query!("SELECT name, total FROM table_counts").select_as::<Count>().await?;
    let total = |name: &str| totals.iter().find(|count| count.name == name).map_or(0, |count| count.total);

    let latest_orders = db::query!(
        "SELECT o.id, c.name AS customer_name, o.status, o.total_cents,
            DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at
        FROM orders o JOIN customers c ON c.id = o.customer_id
        ORDER BY o.id DESC LIMIT 10"
    )
    .select_as::<LatestOrder>()
    .await?;

    Ok(inertia::render("Dashboard", props! {
        counts => Counts { products: total("products"), customers: total("customers") },
        latest_orders,
    }))
}
