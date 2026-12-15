use laravel::db;
use laravel::inertia::{self, Page, props};
use laravel::prelude::*;
use serde::Serialize;

use super::php_int;

#[laravel::query]
pub struct SalesFilters {
    days: Option<String>,
}

#[derive(Serialize, db::FromRow)]
struct Row {
    day: String,
    orders: i64,
    revenue_cents: i64,
}

pub async fn sales(Query(filters): Query<SalesFilters>) -> laravel::Result<Page> {
    let days = php_int(filters.days.as_deref(), 30).clamp(1, 365);

    let rows = db::query!(
        "SELECT DATE_FORMAT(d.day, '%Y-%m-%d') AS day, d.orders, d.revenue_cents
        FROM daily_sales d
        WHERE d.day >= DATE('2026-12-01') - INTERVAL {days} DAY AND d.day < DATE('2026-12-01')
        ORDER BY d.day"
    )
    .select_as::<Row>()
    .await?;

    Ok(inertia::render("Reports/Sales", props! { days, rows }))
}

/// Slow on purpose: the same report without the rollup, reading every order of the period.
pub async fn sales_live(Query(filters): Query<SalesFilters>) -> laravel::Result<Page> {
    let days = php_int(filters.days.as_deref(), 30).clamp(1, 365);

    let rows = db::query!(
        "SELECT DATE_FORMAT(o.created_at, '%Y-%m-%d') AS day, COUNT(*) AS orders,
            CAST(SUM(o.total_cents) AS SIGNED) AS revenue_cents
        FROM orders o
        WHERE o.created_at >= DATE('2026-12-01') - INTERVAL {days} DAY AND o.created_at < DATE('2026-12-01')
        GROUP BY day
        ORDER BY day"
    )
    .select_as::<Row>()
    .await?;

    Ok(inertia::render("Reports/Sales", props! { days, rows }))
}
