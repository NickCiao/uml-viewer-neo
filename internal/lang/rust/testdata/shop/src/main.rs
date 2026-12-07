mod cli;

fn main() {
    let till = shop::open();
    cli::run(till.total());
}
