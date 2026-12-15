use std::cmp::Reverse;
use std::collections::{BTreeMap, HashMap};

use laravel::db;
use laravel::prelude::*;
use serde::Serialize;

use crate::http::handlers::php_int;

const ROWS: i64 = 20_000;

#[laravel::query]
pub struct OrdersFilters {
    page: Option<String>,
}

#[derive(db::FromRow)]
struct Order {
    customer_id: i64,
    status: String,
    total_cents: i64,
    created_at: String,
}

#[derive(Serialize)]
struct StatusTotal<'a> {
    status: &'a str,
    orders: i64,
    revenue_cents: i64,
}

#[derive(Serialize)]
struct MonthTotal<'a> {
    month: &'a str,
    orders: i64,
    revenue_cents: i64,
}

#[derive(Serialize)]
struct CustomerTotal {
    customer_id: i64,
    orders: i64,
    revenue_cents: i64,
}

#[derive(Serialize)]
struct OrdersReport<'a> {
    page: i64,
    orders: usize,
    revenue_cents: i64,
    statuses: Vec<StatusTotal<'a>>,
    months: Vec<MonthTotal<'a>>,
    customers: Vec<CustomerTotal>,
}

/// `GET /api/reports/orders`: reads 20,000 orders and groups them here, not in SQL (`SPEC.md`).
pub async fn orders(Query(filters): Query<OrdersFilters>) -> laravel::Result<Response> {
    let page = php_int(filters.page.as_deref(), 1).clamp(1, 50);
    let (after, last) = ((page - 1) * ROWS, page * ROWS);

    let rows = db::query!(
        "SELECT o.customer_id, o.status, o.total_cents,
            DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at
        FROM orders o
        WHERE o.id > {after} AND o.id <= {last}"
    )
    .select_as::<Order>()
    .await?;

    let mut revenue_cents = 0;
    let mut statuses: BTreeMap<&str, (i64, i64)> = BTreeMap::new();
    let mut months: BTreeMap<&str, (i64, i64)> = BTreeMap::new();
    let mut customers: HashMap<i64, (i64, i64)> = HashMap::new();
    for order in &rows {
        revenue_cents += order.total_cents;
        for (count, revenue) in [
            statuses.entry(&order.status).or_default(),
            months.entry(&order.created_at[..7]).or_default(),
            customers.entry(order.customer_id).or_default(),
        ] {
            *count += 1;
            *revenue += order.total_cents;
        }
    }

    let mut customers: Vec<CustomerTotal> = customers
        .into_iter()
        .map(|(customer_id, (orders, revenue_cents))| CustomerTotal { customer_id, orders, revenue_cents })
        .collect();
    customers.sort_unstable_by_key(|customer| (Reverse(customer.revenue_cents), customer.customer_id));
    customers.truncate(10);

    Ok(Json(OrdersReport {
        page,
        orders: rows.len(),
        revenue_cents,
        statuses: statuses
            .into_iter()
            .map(|(status, (orders, revenue_cents))| StatusTotal { status, orders, revenue_cents })
            .collect(),
        months: months
            .into_iter()
            .map(|(month, (orders, revenue_cents))| MonthTotal { month, orders, revenue_cents })
            .collect(),
        customers,
    })
    .into_response())
}
