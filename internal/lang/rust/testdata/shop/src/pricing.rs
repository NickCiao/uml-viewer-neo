use crate::money::Money;

pub trait Priced {
    fn price(&self) -> Money;

    fn label(&self) -> String {
        let p = self.price();
        if p == Money::zero() { "free".to_string() } else { format!("{p}") }
    }
}

pub(crate) trait Taxed: Priced + Send {
    fn tax(&self) -> Money { Money(self.price().0 / 10) }
}

pub fn discount(total: Money, coupon: Option<&str>) -> Money {
    let Some(code) = coupon else { return total; };
    match code {
        "HALF" => Money(total.0 / 2),
        "TEN" | "10" if total.0 > 1000 => Money(total.0 - 100),
        _ => total,
    }
}
