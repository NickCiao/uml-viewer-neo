//! A shop.
#![allow(dead_code)]

pub mod cart;
pub mod checkout;
pub mod money;
mod pricing;

pub use cart::basket::Basket;

/// Opens the shop.
pub fn open() -> checkout::Till {
    checkout::Till::new()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn opens() {
        if open().total() > 0 { panic!() }
    }
}
