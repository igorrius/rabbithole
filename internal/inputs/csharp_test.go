package inputs_test

import "testing"

const csharpShop = `namespace Shop;

public class Order
{
    public int Id { get; set; }
    public string Name { get; set; }
    public string Secret { get; private set; }
    public List<Line> Lines { get; set; }
}
public class Line { public string Title { get; set; } }
public enum Status { New, Paid }
public record NewOrder([property: StringLength(40)] string Name, [Required] string Note, int Count, Status Status, Address Address);
public record Address(string City);
public class Shape { [MaxLength(9)] public string Name { get; set; } public string Note { get; set; } public string Hidden { get; } }
public class ShopContext : DbContext { public DbSet<Order> Orders => Set<Order>(); public DbSet<Line> Lines { get; set; } }
public interface IRepository<T> { Task<T> GetByIdAsync(int id); Task AddAsync(T entity); }
public class Create : IRequest<int> { public string Name { get; set; } public string Note { get; set; } }
public class CreateValidator : AbstractValidator<Create>
{
    public CreateValidator() { RuleFor(x => x.Name).NotEmpty().MaximumLength(40).WithMessage("too long"); RuleFor(x => x.Note).NotEmpty(); }
}
public class CreateHandler(ShopContext db) : IRequestHandler<Create, int>
{
    public async Task<int> Handle(Create request, CancellationToken ct)
    {
        var order = new Order { Name = request.Name };
        db.Orders.Add(order);
        db.Lines.Add(new Line { Title = request.Note });
        return await db.SaveChangesAsync(ct);
    }
}
public static class Queries
{
    public static IQueryable<Order> Called(this IQueryable<Order> orders, string name) => orders.Where(o => o.Name == name);
}
`

func TestCSharp(t *testing.T) {
	const head = `
public class OrdersController : ControllerBase
{
    private const string List = "SELECT * FROM orders WHERE name = @name";
    private static readonly Dictionary<string, string> Columns = new() { ["name"] = "o.name" };
    private readonly SqlConnection _conn;
    private readonly ShopContext _db;
    private readonly IRepository<Order> _orders;
    private readonly IMapper _mapper;
    private readonly IMediator _mediator;

    [HttpPost("{id}")]
    public async Task<IActionResult> handle(`
	for _, x := range []example{
		{"text", "string sort) {\nreturn Ok(await _conn.QueryAsync<Order>($\"SELECT * FROM orders ORDER BY {sort}\"));", []string{"sort > text of reads orders"}},
		{"format", "[FromQuery(Name = \"q\")] string name) {\nvar sql = string.Format(\"SELECT * FROM orders WHERE name = '{0}'\", name);\n_conn.Execute(sql);", []string{"q > text of reads orders"}},
		{"put together", "string? name, string by) {\nvar sql = new StringBuilder(\"SELECT * FROM orders\");\nif (!string.IsNullOrEmpty(name)) sql.Append(\" WHERE name = '\").Append(name).Append(\"'\");\nsql.Append($\" ORDER BY {by}\");\n_conn.Query(sql.ToString());", []string{"name > text of reads orders | string.IsNullOrEmpty(name) (weak)", "by > text of reads orders"}},
		{"values", "string id, string name) {\n_conn.QueryFirst<Order>(List, new { name = id });\n_conn.Execute(\"INSERT INTO orders (name) VALUES (@name)\", new { name });\nvar p = new DynamicParameters();\np.Add(\"@note\", name);\n_conn.Execute(\"UPDATE orders SET note = @note\", p, commandType: CommandType.Text);", []string{"id > reads orders by address", "name > writes orders", "name > writes orders"}},
		{"command", "string name) {\nusing var cmd = new SqlCommand(\"SELECT * FROM orders WHERE note = '\" + Request.Query[\"note\"] + \"' AND name = @name\", _conn);\ncmd.Parameters.AddWithValue(\"@name\", name);\ncmd.Parameters.Add(\"@x\", SqlDbType.NVarChar).Value = Request.Headers[\"X-Name\"];\nawait cmd.ExecuteReaderAsync();\nvar other = _conn.CreateCommand();\nother.CommandText = \"DELETE FROM orders WHERE name = '\" + name + \"'\";\nother.ExecuteNonQuery();", []string{"note > text of reads orders", "name > reads orders", "X-Name > reads orders", "name > text of writes orders"}},
		{"procedure", "string name) {\n_conn.Execute(\"dbo.SaveOrder\", new { name }, commandType: CommandType.StoredProcedure);", []string{"name > runs dbo.SaveOrder"}},
		{"kinds", "int limit, string n, Status status, Guid key) {\nif (!int.TryParse(n, out var from)) return BadRequest();\n_conn.Query($\"SELECT * FROM orders WHERE status = '{status}' AND id = '{key}' LIMIT {limit} OFFSET {from}\");", []string{"status (one of a list) > text of reads orders", "key (UUID) > text of reads orders", "limit (number) > text of reads orders", "n (number) > text of reads orders"}},
		{"chosen", "string sort) {\nvar col = Columns[sort];\nvar way = sort switch { \"a\" or \"b\" => \"ASC\", _ => \"DESC\" };\nif (Columns.TryGetValue(sort, out var other)) _conn.Query(\"SELECT * FROM orders ORDER BY \" + col + way + other);", nil},
		{"allowed", "string sort) {\nif (sort is null || !Columns.ContainsKey(sort)) return BadRequest();\n_conn.Query(\"SELECT * FROM orders ORDER BY \" + sort);", []string{"sort > text of reads orders | sort is null (weak) | Columns.ContainsKey(sort)"}},
		{"body", "NewOrder dto) {\n_conn.Execute(\"INSERT INTO orders VALUES (@a, @b, @c, @d)\", new { a = dto.Name, b = dto.Note, c = dto.Count, d = dto.Address?.City });", []string{"Name > writes orders | StringLength(40)", "Note > writes orders | Required (weak)", "Count (number) > writes orders", "Address.City > writes orders"}},
		{"what can be set", "[FromBody] Shape dto) {\n_conn.Execute(\"INSERT INTO orders VALUES (@Name, @Note, @Hidden)\", dto);", []string{"Name > writes orders | MaxLength(9)", "Note > writes orders"}},
		{"entity framework", "string name, string like) {\nvar list = await _db.Orders.Where(o => o.Name == name && o.Id > 3).OrderBy(o => o.Name).ToListAsync();\n_db.Orders.Any(o => o.Name.Contains(like));\nvar q = from o in _db.Orders where o.Name == name select o;\n_db.Orders.Called(name);", []string{"name > reads Order", "like > reads Order", "name > reads Order", "name > reads Order"}},
		{"text for entity framework", "string by, string name) {\n_db.Orders.FromSqlRaw(\"SELECT * FROM orders WHERE name = {0} ORDER BY \" + by, name);\n_db.Orders.FromSqlInterpolated($\"SELECT * FROM orders WHERE name = {name}\");\n_db.Database.ExecuteSqlRawAsync($\"DELETE FROM orders WHERE name = '{name}'\");\n_db.Database.ExecuteSqlAsync($\"DELETE FROM orders WHERE name = {name}\");", []string{"by > text of reads orders", "name > reads orders", "name > reads orders", "name > text of writes orders", "name > writes orders"}},
		{"records", "int id, Shape dto) {\nvar order = await _db.Orders.FirstOrDefaultAsync(o => o.Id == id);\norder.Name = dto.Name;\norder.Lines.Add(new Line { Title = dto.Note });\nawait _db.SaveChangesAsync();", []string{"id (number) > reads Order by address", "Note > writes Line", "Name > writes Order | MaxLength(9)"}},
		{"all of a list", "string name) {\nforeach (var o in _db.Orders.Where(o => o.Id > 1)) { o.Name = name; }\n_db.SaveChanges();\n_db.Orders.ExecuteUpdate(s => s.SetProperty(o => o.Name, name));", []string{"name > writes Order", "name > writes Order"}},
		{"repository and mapper", "Shape dto, int id) {\nvar order = _mapper.Map<Order>(dto);\nawait _orders.AddAsync(order);\nawait _orders.GetByIdAsync(id);", []string{"Name > writes Order | MaxLength(9)", "id (number) > reads Order by address"}},
		{"mediator", "[FromBody] Create command) {\nreturn Ok(await _mediator.Send(command));", []string{"Name > writes Order | RuleFor(x => x.Name).NotEmpty() (weak) | RuleFor(x => x.Name).NotEmpty().MaximumLength(40)", "Note > writes Line | RuleFor(x => x.Note).NotEmpty() (weak)"}},
		{"not of the request", "[FromServices] Shape shape, IFormFile file, CancellationToken ct) {\n_conn.Execute(List, new { name = shape.Name, file.FileName });\n_conn.Execute(List, new { name = User.Identity.Name });", nil},
		{"function within", "string name) {\nreturn Find();\nIActionResult Find() { _conn.Query(\"SELECT * FROM orders WHERE name = '\" + name + \"'\"); return Ok(); }", []string{"name > text of reads orders"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			src := map[string]string{"A.cs": csharpShop + head + x.code + "\n    }\n}\n"}
			same(t, flowsOf(t, "cs", "POST /orders/{id:int}", src), x.want)
		})
	}
}

func TestCSharpThroughCalls(t *testing.T) {
	src := map[string]string{"A.cs": csharpShop + `
public static class Routes
{
    public static async Task<IResult> handle(IOrders orders, string sort, Shape dto)
    {
        orders.List(sort);
        await orders.Rename(1, dto.Name);
        return Results.Ok();
    }
}
public interface IOrders { void List(string sort); Task Rename(int id, string name); }
public class Orders : IOrders
{
    private readonly NpgsqlConnection _db;
    private readonly ShopContext _context;
    public Orders(NpgsqlConnection db, ShopContext context) { _db = db; _context = context; }
    public void List(string sort) => _db.Query<Order>("SELECT * FROM orders" + By(sort));
    private static string By(string by) => by == null ? "" : " ORDER BY " + by;
    public async Task Rename(int id, string name)
    {
        var o = await _context.Orders.FindAsync(id);
        o!.Name = name.Trim();
        await _context.SaveChangesAsync();
    }
}
`}
	same(t, flowsOf(t, "cs", "POST /orders", src), []string{"sort > text of reads orders | by == null (weak)", "Name > writes Order"})
}
