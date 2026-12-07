use std::fmt;

#[derive(Clone, Copy, PartialEq, serde::Serialize)]
pub struct Money(pub u32);

impl fmt::Display for Money {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}.{:02}", self.0 / 100, self.0 % 100)
    }
}

impl Money {
    pub const fn zero() -> Self { Money(0) }

    pub(crate) fn add(self, other: Money) -> Money {
        Money(self.0 + other.0)
    }

    fn cents(self) -> u32 { self.0 }
}
