# Contributing

1. Change the code and its tests. Plain words in everything a person reads.
2. `make test` must pass: it runs in Docker, without a network, and asks for 100 % of the statements.
3. What the SDK writes and sends is a contract, the same in all four languages: [spec/SDK-DESIGN.md](spec/SDK-DESIGN.md).
   A change there begins in the maintainers' shared project (not published), with new golden files, and goes into all four.
4. The standard library only, in the SDK and in its tests. Go 1.23 or newer.
5. Every call that can wait takes a `context.Context`; what goes on is an `iter.Seq2`. Every error is an `*Error`, or a
   file error as Go gives it.
6. Public files hold no customer names, no addresses and no accounts.
