import { Link, router } from '@inertiajs/react';
import { useState } from 'react';
import { Layout, money } from '../../components/layout';
import type { AppInfo } from '../../components/layout';

type Product = { id: number; sku: string; name: string; category: string; price_cents: number; stock: number };
type Props = {
    app: AppInfo;
    q: string;
    products: { data: Product[]; per_page: number; total: number | null; next: { id: number; name: string } | null };
};

export default function ProductsIndex({ app, q, products }: Props) {
    const [search, setSearch] = useState(q);
    const next = products.next && (q ? { q, after_name: products.next.name, after_id: products.next.id } : { after_id: products.next.id });

    return (
        <Layout app={app} title="Products">
            <form onSubmit={(e) => { e.preventDefault(); router.get('/products', { q: search }); }}>
                <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Name starts with…" />
            </form>
            <p className="muted">{products.total === null ? `Names starting with “${q}”` : `${products.total.toLocaleString()} products`}</p>
            <table>
                <thead><tr><th>SKU</th><th>Name</th><th>Category</th><th className="num">Price</th><th className="num">Stock</th></tr></thead>
                <tbody>
                    {products.data.map((p) => (
                        <tr key={p.id}>
                            <td>{p.sku}</td><td>{p.name}</td><td>{p.category}</td>
                            <td className="num">{money(p.price_cents)}</td><td className="num">{p.stock}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
            <p>
                {next && <Link href="/products" data={next}>Next →</Link>}
            </p>
        </Layout>
    );
}
