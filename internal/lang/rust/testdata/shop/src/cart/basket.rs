use crate::money::Money;
use crate::pricing::{self, Priced};

struct Line { price: Money, qty: u32 }

#[derive(Default)]
pub struct Basket { lines: Vec<Line> }

impl Basket {
    pub fn add(&mut self, price: Money, qty: u32) -> Result<(), String> {
        if self.lines.len() >= super::limit() {
            return Err("full".into());
        }
        for line in self.lines.iter_mut() {
            if line.price == price && qty > 0 {
                line.qty += qty;
                return Ok(());
            }
        }
        self.lines.push(Line { price, qty });
        Ok(())
    }

    fn parse(text: &str) -> Result<u32, std::num::ParseIntError> {
        let n: u32 = text.trim().parse()?;
        Ok(n)
    }
}

impl Priced for Basket {
    fn price(&self) -> Money {
        let mut total = Money::zero();
        for l in &self.lines { total = total.add(Money(l.price.0 * l.qty)); }
        pricing::discount(total, None)
    }
}

impl Line {
    pub fn total(&self) -> u32 { self.price.0 * self.qty }
}
