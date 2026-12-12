"""Job: the exception a test raises to say "not applicable, skip me"."""


class Skip(Exception):
    pass
